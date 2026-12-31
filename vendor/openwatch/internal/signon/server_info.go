// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package signon

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"

	"openwatch/internal/version"
)

// Server info discovery returns the lobby port and build metadata without opening an account session.
const (
	kindServerInfo    = 10
	maxServerInfoJSON = 512
	maxInfoFieldRunes = 64
)

// ServerInfo is the unauthenticated metadata returned by kindServerInfo (10).
// Servers older than kindServerInfo close the connection immediately, letting launchers fall back cleanly to DiscoverLobby.
type ServerInfo struct {
	LobbyPort uint16 `json:"lobby_port,omitempty"`
	Version   string `json:"version,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Protocol  int    `json:"protocol,omitempty"`
}

func sanitizeInfoText(raw string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, raw)
	cleaned = strings.TrimSpace(cleaned)
	runes := []rune(cleaned)
	if len(runes) > maxInfoFieldRunes {
		cleaned = strings.TrimSpace(string(runes[:maxInfoFieldRunes]))
	}
	return cleaned
}

func (s *Server) serverInfoPayload() []byte {
	ver := sanitizeInfoText(s.cfg.ServerVersion)
	if ver == "" {
		ver = sanitizeInfoText(version.Release)
	}
	commit := sanitizeInfoText(s.cfg.ServerCommit)
	if commit == "" {
		commit = sanitizeInfoText(version.Commit)
	}
	proto := s.cfg.ServerProtocol
	if proto <= 0 {
		proto = CurrentServerProtocol
	}
	info := ServerInfo{
		LobbyPort: s.cfg.LobbyPort,
		Version:   ver,
		Commit:    commit,
		Protocol:  proto,
	}
	raw, err := json.Marshal(info)
	if err != nil || len(raw) > maxServerInfoJSON {
		return nil
	}
	reply := make([]byte, 0, len(magic)+1+2+len(raw))
	reply = append(reply, magic...)
	reply = append(reply, kindServerInfo)
	reply = appendU16(reply, uint16(len(raw)))
	reply = append(reply, raw...)
	return reply
}

func (s *Server) writeServerInfo(conn net.Conn) {
	if len(s.infoReply) == 0 {
		return
	}
	_, _ = conn.Write(s.infoReply)
}

// DiscoverServerInfo queries a server's lobby port and build metadata without signing in.
// It returns an error against older servers that do not implement kindServerInfo, allowing callers
// to fall back to DiscoverLobby and mark the server as a legacy build.
func DiscoverServerInfo(ctx context.Context, address string) (lobby string, info ServerInfo, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", address)
	if err != nil {
		return "", ServerInfo{}, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return "", ServerInfo{}, err
	}
	if _, err := io.WriteString(conn, magic+string(byte(kindServerInfo))); err != nil {
		return "", ServerInfo{}, err
	}
	var head [len(magic) + 1 + 2]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return "", ServerInfo{}, err
	}
	size := int(binary.BigEndian.Uint16(head[len(magic)+1:]))
	if string(head[:len(magic)]) != magic || head[len(magic)] != kindServerInfo || size == 0 || size > maxServerInfoJSON {
		return "", ServerInfo{}, fmt.Errorf("%w: server info reply", errProtocol)
	}
	raw, err := readFull(conn, size)
	if err != nil {
		return "", ServerInfo{}, err
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return "", ServerInfo{}, fmt.Errorf("%w: server info json: %v", errProtocol, err)
	}
	info.Version = sanitizeInfoText(info.Version)
	info.Commit = sanitizeInfoText(info.Commit)
	if info.Protocol < 0 {
		info.Protocol = 0
	}
	if info.LobbyPort != 0 {
		host, _, splitErr := net.SplitHostPort(conn.RemoteAddr().String())
		if splitErr != nil {
			return "", ServerInfo{}, splitErr
		}
		lobby = net.JoinHostPort(host, strconv.Itoa(int(info.LobbyPort)))
	}
	return lobby, info, nil
}
