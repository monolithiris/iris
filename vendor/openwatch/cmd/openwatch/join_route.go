// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"fmt"
	"net"
	"net/netip"
)

// joinRoute selects an IPv4 interface without sending a datagram. The game
// server endpoint comes only from the authenticated password welcome.
func joinRoute(endpoint string) (netip.Addr, error) {
	target, err := netip.ParseAddrPort(endpoint)
	if err != nil || !target.Addr().Is4() || target.Port() == 0 || target.Addr().IsUnspecified() || target.Addr().IsMulticast() ||
		target.Addr().IsLinkLocalUnicast() {
		return netip.Addr{}, fmt.Errorf("game endpoint %q needs a unicast IPv4 address and port", endpoint)
	}
	ip := target.Addr().As4()
	if ip[0] == 0 || ip[0] >= 224 {
		return netip.Addr{}, fmt.Errorf("game endpoint %q is not a usable unicast IPv4 address", endpoint)
	}
	if target.Addr().IsLoopback() {
		return netip.Addr{}, nil
	}
	conn, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(target))
	if err == nil {
		defer conn.Close()
		local := conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
		if !local.Is4() || local.IsUnspecified() || local.IsLoopback() {
			return netip.Addr{}, fmt.Errorf("game endpoint %s has no non-loopback IPv4 route", target)
		}
		return local, nil
	}
	// Wine/Proton: Go's UDP dial runs WSAIoctl(SIO_UDP_CONNRESET), which Wine rejects (winapi #10045).
	local, ferr := joinRouteFromInterfaces()
	if ferr != nil {
		return netip.Addr{}, fmt.Errorf("selecting the game server route: %w", err)
	}
	return local, nil
}

// joinRouteFromInterfaces picks the first up non-loopback IPv4 address.
func joinRouteFromInterfaces() (netip.Addr, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return netip.Addr{}, err
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			default:
				continue
			}
			ip4 := ip.To4()
			if ip4 == nil {
				continue
			}
			addr, ok := netip.AddrFromSlice(ip4)
			if !ok || !addr.IsValid() || addr.IsLoopback() || addr.IsUnspecified() || addr.IsLinkLocalUnicast() {
				continue
			}
			return addr.Unmap(), nil
		}
	}
	return netip.Addr{}, fmt.Errorf("no non-loopback IPv4 interface")
}
