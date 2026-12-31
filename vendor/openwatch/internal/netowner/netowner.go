// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package netowner finds the process at the other end of a loopback TCP connection, so that a server can tell which
// program on this PC connected to it. An address alone proves nothing: any program, or a web page through a name that
// resolves to 127.0.0.1, can connect from loopback.
package netowner

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
)

// Process is a running program: its id, the full path of its image and when it started. The start tells a process
// from a later one given the same id.
type Process struct {
	PID     uint32
	Image   string
	Started int64 // nanoseconds since 1970
}

var (
	// ErrNotFound means no connection of the system's table matches.
	ErrNotFound = errors.New("netowner: no such connection in the system's TCP table")
	// ErrUnsupported means the lookup is not available here.
	ErrUnsupported = errors.New("netowner: not supported on this system")
	// ErrEnded means the process has ended, though something still holds it open.
	ErrEnded = errors.New("netowner: the process has ended")
)

// Lookup returns the running process with this id.
func Lookup(pid uint32) (Process, error) { return lookup(pid) }

// Peer returns the process that owns the other end of conn, a TCP connection between two IPv4 addresses of this PC.
func Peer(conn net.Conn) (Process, error) {
	local, err := addrPort(conn.LocalAddr())
	if err != nil {
		return Process{}, err
	}
	remote, err := addrPort(conn.RemoteAddr())
	if err != nil {
		return Process{}, err
	}
	// The peer's socket is the row whose own end is our remote end.
	return owner(remote, local)
}

func addrPort(a net.Addr) (netip.AddrPort, error) {
	tcp, ok := a.(*net.TCPAddr)
	if !ok {
		return netip.AddrPort{}, fmt.Errorf("netowner: %v is not a TCP address", a)
	}
	ap := tcp.AddrPort()
	if !ap.Addr().Unmap().Is4() {
		return netip.AddrPort{}, fmt.Errorf("netowner: %v is not IPv4", a)
	}
	return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port()), nil
}
