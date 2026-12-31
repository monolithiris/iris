// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gameroute

import (
	"net"
	"net/netip"
	"time"
)

// Conn is a UDP socket of the routes': a *net.UDPConn, or where Go's sockets cannot be made, one made with the
// system's own calls (sysConn). Under Wine and Proton, Go's UDP sockets fail: Go asks every one for
// SIO_UDP_CONNRESET and SIO_UDP_NETRESET, which Wine refuses (WSAEOPNOTSUPP, as cmd/openwatch/join_route.go found).
type Conn interface {
	Read(b []byte) (int, error)
	Write(b []byte) (int, error)
	ReadFromUDPAddrPort(b []byte) (int, netip.AddrPort, error)
	WriteToUDPAddrPort(b []byte, to netip.AddrPort) (int, error)
	SetReadDeadline(t time.Time) error
	LocalAddr() net.Addr
	Close() error
}

var _ Conn = (*net.UDPConn)(nil)

// forceSys has dial and Listen make the system's sockets even where Go's work, for the tests of sysConn.
var forceSys = false

// dialOne opens a socket that sends to server and reads only what server sends.
func dialOne(server netip.AddrPort) (Conn, error) {
	if !forceSys {
		c, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(server))
		if err == nil {
			return c, nil
		}
		if s, serr := sysDial(server); serr == nil {
			return s, nil
		}
		return nil, err
	}
	return sysDial(server)
}

// Listen opens a socket bound to addr (port 0: any free one); a zero address binds every interface.
func Listen(addr netip.AddrPort) (Conn, error) {
	if !forceSys {
		c, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(addr))
		if err == nil {
			return c, nil
		}
		if s, serr := sysListen(addr); serr == nil {
			return s, nil
		}
		return nil, err
	}
	return sysListen(addr)
}

// LocalPort is the port a socket is bound to.
func LocalPort(c Conn) int {
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return a.Port
	}
	return 0
}
