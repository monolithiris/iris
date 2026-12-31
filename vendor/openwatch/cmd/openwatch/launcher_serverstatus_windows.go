// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"openwatch/internal/jamhandshake"
	"openwatch/internal/signon"
	"openwatch/internal/version"
)

type launcherServerStatus struct {
	Online         bool
	Latency        time.Duration
	Players        int
	HasPlayers     bool
	NoStatus       bool
	Unavailable    bool // An SSH address cannot be queried before the player signs in.
	ServerVersion  string
	ServerCommit   string
	ServerProtocol int
	VersionKnown   bool
}

type serverVersionState int

const (
	serverVersionOK serverVersionState = iota
	serverVersionOutdated
	serverVersionNewer
)

type serverVersionNotice struct {
	State   serverVersionState
	Summary string
}

// classifyServerVersion evaluates whether an online/connected server is up to date relative to the launcher's
// protocol milestone, major.minor release compatibility, and any signed feed minimum server version.
// Launcher-only patch updates (e.g. v1.0.3 launcher vs v1.0.1 server) stay compatible unless minServerVer
// in the signed feed explicitly requires a newer patch version.
func classifyServerVersion(serverVer, serverCommit string, serverProto int, known bool, clientVer, minServerVer string) serverVersionNotice {
	if !known {
		return serverVersionNotice{State: serverVersionOK}
	}
	clientParsed, hasClient := version.Parse(clientVer)
	minParsed, hasMin := version.Parse(minServerVer)
	if serverProto < signon.CurrentServerProtocol {
		if serverVer != "" {
			want := minServerVer
			if !hasMin && hasClient {
				want = clientVer
			}
			if want != "" {
				return serverVersionNotice{
					State:   serverVersionOutdated,
					Summary: fmt.Sprintf("Outdated server (%s · %s available)", serverVer, want),
				}
			}
			return serverVersionNotice{
				State:   serverVersionOutdated,
				Summary: fmt.Sprintf("Outdated server (%s)", serverVer),
			}
		}
		return serverVersionNotice{
			State:   serverVersionOutdated,
			Summary: "Older server build — some recent fixes may be unavailable.",
		}
	}
	serverParsed, hasServer := version.Parse(serverVer)
	if hasServer {
		// Exact patch comparison against explicit signed feed min_server_version when configured.
		if hasMin {
			if cmp, ok := version.Compare(serverVer, minServerVer); ok && cmp < 0 {
				return serverVersionNotice{
					State:   serverVersionOutdated,
					Summary: fmt.Sprintf("Outdated server (%s · %s available)", serverVer, minServerVer),
				}
			}
			_ = minParsed
		}
		// Major.Minor comparison against the launcher's own release version so launcher-only patch updates
		// (e.g. v1.0.3 launcher with a v1.0.1 server) do not falsely warn players.
		if hasClient {
			if serverParsed[0] < clientParsed[0] || (serverParsed[0] == clientParsed[0] && serverParsed[1] < clientParsed[1]) {
				return serverVersionNotice{
					State:   serverVersionOutdated,
					Summary: fmt.Sprintf("Outdated server (%s · %s available)", serverVer, clientVer),
				}
			}
			if serverParsed[0] > clientParsed[0] || (serverParsed[0] == clientParsed[0] && serverParsed[1] > clientParsed[1]) {
				return serverVersionNotice{
					State:   serverVersionNewer,
					Summary: fmt.Sprintf("Server running newer version (%s) — launcher update may be needed.", serverVer),
				}
			}
		}
	}
	_ = serverCommit
	return serverVersionNotice{State: serverVersionOK}
}

func formatServerBuild(ver, commit string, proto int, known bool) string {
	if !known {
		return "Unknown"
	}
	switch {
	case ver != "" && commit != "":
		return ver + " (" + commit + ")"
	case ver != "":
		return ver
	case commit != "":
		return commit
	case proto < signon.CurrentServerProtocol:
		return "Older build (no version reported)"
	default:
		return "Unknown"
	}
}

func probeLauncherServer(ctx context.Context, address, lobby string) launcherServerStatus {
	var info signon.ServerInfo
	var gotInfo bool
	probedSignIn := false
	if lobby == "" {
		if strings.HasPrefix(strings.ToLower(address), "ssh://") {
			return launcherServerStatus{Unavailable: true}
		}
		probedSignIn = true
		var err error
		if discovered, si, infoErr := signon.DiscoverServerInfo(ctx, address); infoErr == nil {
			info, gotInfo = si, true
			lobby = discovered
		}
		if lobby == "" {
			lobby, err = signon.DiscoverLobby(ctx, address)
			if err != nil {
				// Older sign-in servers at the standard port use the default lobby port.
				// The lobby still has to answer the status request.
				host, port, splitErr := net.SplitHostPort(address)
				if splitErr != nil || port != strconv.Itoa(signon.DefaultPort) {
					return launcherServerStatus{NoStatus: true}
				}
				lobby = net.JoinHostPort(host, strconv.Itoa(signon.DefaultLobbyPort))
			}
		}
	}
	result, err := jamhandshake.GetLobbyStatus(ctx, lobby)
	if err != nil {
		return launcherServerStatus{NoStatus: result.Connected}
	}
	st := launcherServerStatus{
		Online:     true,
		Latency:    result.Latency,
		Players:    result.Players,
		HasPlayers: result.HasPlayers,
	}
	if gotInfo {
		st.ServerVersion = info.Version
		st.ServerCommit = info.Commit
		st.ServerProtocol = info.Protocol
		st.VersionKnown = true
	} else if probedSignIn {
		// Reached an online server that did not answer kindServerInfo: legacy pre-version-reporting build.
		st.VersionKnown = true
	}
	return st
}
