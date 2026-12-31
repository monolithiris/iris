// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"fmt"
	"os"
	"testing"

	"openwatch/internal/game/script/runtime"
)

// TestMain fails the run on any node field read by value where stock reads it by reference, or the reverse
// (runtime/read_slots.csv, runtime.GuardReads).
func TestMain(m *testing.M) {
	reads := runtime.GuardReads()
	code := m.Run()
	if bad := reads(); len(bad) > 0 {
		fmt.Fprintf(os.Stderr, "node field reads that use the other slot than stock (runtime/read_slots.csv):\n")
		for _, b := range bad {
			fmt.Fprintln(os.Stderr, "  "+b)
		}
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}
