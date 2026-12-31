// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"testing"

	"openwatch/internal/game/eventlog"
)

// Catches: a movement passive with no Ability state (Genji's double jump, Echo's glide, Lucio's wall ride, Wrecking Ball's
// slam) left no matrix line, so its row could not tell it from a press that did nothing (live 2026-11-17).
func TestTheMoveWatchLogsTheMovesOfMovementPassives(t *testing.T) {
	var lines []string
	was := eventlog.On
	eventlog.On = true
	eventlog.SetSink(func(l string) { lines = append(lines, l) })
	defer func() { eventlog.On = was; eventlog.SetSink(nil) }()
	var w moveWatch
	frame := 0
	step := func(air, wall bool, v [3]float64) { frame++; w.step(frame, air, wall, v) }
	step(false, false, [3]float64{})
	vy := 6.0
	step(true, false, [3]float64{0, vy, 0}) // take-off
	for range 10 {
		vy -= 0.28 // free fall: no slow fall
		step(true, false, [3]float64{0, vy, 0})
	}
	vy = 6
	step(true, false, [3]float64{0, vy, 0}) // a second jump in the air
	for range 60 {
		vy = max(vy-0.28, -2) // falls to a glide's speed, then holds it
		step(true, false, [3]float64{0, vy, 0})
	}
	step(true, true, [3]float64{0, 1, 0})     // a wall
	step(true, false, [3]float64{0, -25, 0})  // a slam
	step(true, false, [3]float64{20, -25, 0}) // fast over the ground
	text := strings.Join(lines, "\n")
	for _, want := range []string{"move take-off", "move air-jump", "move air-hold", "move wall", "move fast-drop", "move fast frame"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q line in:\n%s", want, text)
		}
	}
	if strings.Count(text, "move air-jump") != 1 || strings.Count(text, "move air-hold") != 1 {
		t.Errorf("one air jump and one air hold wanted:\n%s", text)
	}
}
