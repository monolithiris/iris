// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"context"
	"net/netip"
	"slices"
	"time"

	"openwatch/internal/launcher"
	"openwatch/internal/logx"
	"openwatch/internal/replays"
)

// withReplay permits the sign-in's own address or the public IPv4 addresses of its replay proxy, on the URL's port.
// A loopback replay reached through SSH must use the port the tunnel forwards.
func withReplay(r launcher.Request, root string, reached netip.Addr, tunnelPort int, log logx.Logger) launcher.Request {
	got, _ := withReplayPolicy(r, root, reached, tunnelPort, log)
	return got
}

func withReplayPolicy(r launcher.Request, root string, reached netip.Addr, tunnelPort int, log logx.Logger) (launcher.Request, string) {
	if root == "" {
		return r, ""
	}
	u, port, err := replays.ParseRoot(root)
	if err != nil {
		log.Warnf("[replays] The server's replay URL is invalid (%v).", err)
		return r, ""
	}
	host := u.Hostname()
	ip, ipErr := netip.ParseAddr(host)
	addrs := []netip.Addr{ip}
	addName := ipErr != nil && !slices.Contains(r.Names, host)
	if ipErr != nil {
		if !launcher.ValidHostName(host) || (addName && len(r.Names) >= launcher.MaxNames) {
			log.Warnf("[replays] The server's replay host cannot be added to the launch request.")
			return r, ""
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		addrs, err = lookupHost(ctx, host)
		cancel()
		if err != nil {
			log.Warnf("[replays] The server's replay host did not resolve (%v).", err)
			return r, ""
		}
	}
	reached = reached.Unmap()
	allowed := false
	remaining := min(8, launcher.MaxAllow-len(r.Allow))
	for _, addr := range addrs {
		addr = addr.Unmap()
		if !addr.Is4() || (addr != reached && (!publicIPv4(addr) || thisPC(addr))) ||
			(addr.IsLoopback() && tunnelPort != 0 && port != tunnelPort) {
			continue
		}
		destination := launcher.Allow{Addr: addr, Port: port}
		if slices.Contains(r.Allow, destination) {
			allowed = true
		} else if remaining > 0 {
			r.Allow = append(r.Allow, destination)
			remaining--
			allowed = true
		}
	}
	if allowed && addName {
		r.Names = append(r.Names, host)
	}
	if !allowed {
		log.Warnf("[replays] The server's replay URL has no permitted destination.")
		return r, ""
	}
	return r, root
}
