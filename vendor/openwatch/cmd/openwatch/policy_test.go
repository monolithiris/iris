// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

import "testing"

// TestPolicyCheckDataOnlyDifferences: the install add-on hint is for differences in data/casc/data alone.
func TestPolicyCheckDataOnlyDifferences(t *testing.T) {
	if !dataOnly([]string{"changed: data/casc/data/0100000001.idx", "not part of the game (extra data file): data/casc/data/data.033"}) {
		t.Fatal("data-only differences not seen as such")
	}
	if dataOnly([]string{"changed: data/casc/data/data.000", "changed: bin/client.exe"}) {
		t.Fatal("a code difference seen as data only")
	}
}
