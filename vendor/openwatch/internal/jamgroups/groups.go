// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package jamgroups names the CRCs of the protocol groups the lobby speaks, with the message ids seen in each.
//
// A group is a set of messages that the client announces by CRC. The CRCs and their names are the table
// data/hash_names_174.csv (hashnames_gen.go, written by tools/hashnames): the names are ours, as no name source holds
// them; the ids come from the client's schemas (data/schemas_174.json).
package jamgroups

// IsTelemetry reports whether crc is a group of client reports that ask for no answer and carry nothing the lobby needs.
func IsTelemetry(crc uint32) bool {
	switch crc {
	case ClientReports, ScreenTimeReports, UsageReports, PingResults:
		return true
	}
	return false
}
