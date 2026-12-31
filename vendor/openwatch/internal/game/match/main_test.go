// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"testing"

	"openwatch/internal/game/script/runtime"
)

// TestMain switches the input recording off: test matches never end, so a recording's file would stay open and
// Windows could not remove the test's temporary folder. TestInputRecording turns it back on for itself. The searches the tick
// takes the answer of once they are done run at their ask (inlineSearches), unless OW_ASYNC_SEARCHES is set. Every node field
// the matches read by value where stock reads it by reference (or the reverse, read_slots.csv) fails the run. With
// OW_CENSUS_OUT set the run's per-world census (worldCensus) is written there at its end.
func TestMain(m *testing.M) {
	os.Setenv("OW174_INPUT_RECORD", "off")
	inlineSearches = os.Getenv("OW_ASYNC_SEARCHES") == ""
	reads := runtime.GuardReads()
	out := os.Getenv(censusEnv)
	census := &worldCensus{rows: map[censusKey]*censusRow{}}
	if out != "" {
		runtime.Census = census
	}
	code := m.Run()
	if out != "" {
		runtime.Census = nil
		if err := census.write(out); err != nil {
			fmt.Fprintln(os.Stderr, "census:", err)
			code = 1
		}
	}
	if bad := reads(); len(bad) > 0 {
		fmt.Fprintf(os.Stderr, "node field reads that use the other slot than stock (runtime/read_slots.csv):\n")
		for _, b := range bad {
			fmt.Fprintln(os.Stderr, "  "+b)
		}
		if code == 0 {
			code = 1
		}
	}
	if besideDir != "" {
		os.RemoveAll(besideDir)
	}
	if gameModelsPath != "" {
		os.RemoveAll(gameModelsPath)
	}
	os.Exit(code)
}
