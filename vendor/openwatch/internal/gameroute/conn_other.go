// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows

package gameroute

import (
	"errors"
	"net/netip"
)

// Off Windows Go's own sockets work everywhere, so there is no other kind.
var errNoSys = errors.New("gameroute: no system sockets off Windows")

func sysDial(netip.AddrPort) (Conn, error)   { return nil, errNoSys }
func sysListen(netip.AddrPort) (Conn, error) { return nil, errNoSys }
