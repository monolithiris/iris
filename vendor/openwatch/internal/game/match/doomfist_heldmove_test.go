// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/eventlog"
)

// With the matrix log on, a tap Rocket Punch with nobody ahead writes a "server-only move" line for each command frame whose
// tick ran the dash's server-only drive (0xD06 n76 st42, n80 st44: the client never runs them) and none for the frame the
// client's own timer ends the hold in (restepAtHoldEnd steps it again without them). The desync judge (tools/desync.py
// replayed_unpinned) takes a move_mismatch at such a frame inside the pin's window as the client's replay after its own pin
// end, not a desync. Not parallel: eventlog.On.
func TestTheMatrixLogNamesTheFramesTheServerOnlyDriveMoved(t *testing.T) {
	was := eventlog.On
	eventlog.On = true
	defer func() { eventlog.On = was }()
	a, doom, other := doomVersus(t, [3]float64{30, 0, 0}) // nobody in the way: the dash ends by its timer
	var got []string
	eventlog.SetSink(func(l string) { got = append(got, l) }) // after the match points it at its log
	defer eventlog.SetSink(nil)
	a.ackDelay(doom, 0, nil) // owner chunks: the held lines come with them
	a.pressVersus(doom, other, 0, 0, 60)
	a.pressVersus(doom, other, doomPunch, 10, 130)
	moved, begin, end := map[int]bool{}, 0, 0
	for _, l := range got {
		var f int
		switch {
		case strings.HasPrefix(l, "matrix: server-only move frame="):
			fmt.Sscanf(l, "matrix: server-only move frame=%d", &f)
			moved[f] = true
		case strings.HasPrefix(l, "matrix: held begin class=STUStatescriptStateSuppressMovementPrediction frame="):
			fmt.Sscanf(l, "matrix: held begin class=STUStatescriptStateSuppressMovementPrediction frame=%d", &begin)
		case strings.HasPrefix(l, "matrix: held end class=STUStatescriptStateSuppressMovementPrediction frame="):
			fmt.Sscanf(l, "matrix: held end class=STUStatescriptStateSuppressMovementPrediction frame=%d", &end)
		}
	}
	if begin == 0 || end <= begin {
		t.Fatalf("no pin window: begin %d end %d", begin, end)
	}
	if len(moved) < 5 || !moved[end-1] || moved[end] {
		t.Errorf("server-only move frames %v in the pin window [%d, %d]: want the dash's frames up to %d and not the hold's end", moved, begin, end, end-1)
	}
	for f := range moved {
		if f < begin || f > end {
			t.Errorf("server-only move at %d outside the pin window [%d, %d]", f, begin, end)
		}
	}
}
