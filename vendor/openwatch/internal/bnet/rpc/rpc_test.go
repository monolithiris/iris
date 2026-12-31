// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rpc

func binary16(p []byte) int {
	if len(p) < 2 {
		return -1
	}
	return int(p[0])<<8 | int(p[1])
}
