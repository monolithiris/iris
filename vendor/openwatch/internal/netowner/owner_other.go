// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !windows

package netowner

import "net/netip"

func owner(self, other netip.AddrPort) (Process, error) {
	return Process{}, ErrUnsupported
}

func lookup(pid uint32) (Process, error) {
	return Process{}, ErrUnsupported
}
