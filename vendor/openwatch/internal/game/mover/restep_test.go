// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/commands"
)

// The frame a hold of the body ends in (Doomfist's Rocket Punch pin, graph 0xD06, whose server-only n76/n80 drive and weigh the
// body): the server ticks the mover before the statescript of the frame ends them, the owner's client steps that frame itself
// without them. Running the tick again from the checkpoint with the server-only operations ended before the frame gives the
// client's step: the same state as a mover that never had them, while a networked mod still acts there (dz5).
func TestATickRunAgainAtTheHoldsEndLeavesTheServerOnlyModsOut(t *testing.T) {
	t.Parallel()
	walk := func(m *Mover, f int) {
		m.Step(commands.Command{Frame: uint32(f), Follows: uint32(f - 1), Forward: 127, Subframe: commands.NoSubframe}, 0.016, f)
	}
	run := func(so, restep bool) [3]float64 {
		m := testMover()
		m.TrackMods(map[ModKey]ModSpec{{1, 1, 1}: {Index: timeScaleMod, Op: OpSet, Value: 0, ServerOnly: so}}, 0)
		for f := 1; f < 5; f++ {
			walk(m, f)
		}
		cp, ok := m.Checkpoint()
		if !ok {
			t.Fatal("no checkpoint of a plain mover")
		}
		walk(m, 5)
		if restep {
			if !cp.ServerOnlyActs(5) {
				return m.Position
			}
			m.Restore(cp)
			if !m.EndServerOnlyBefore(5) {
				t.Fatal("the server-only mod did not act in 5")
			}
			walk(m, 5)
		}
		m.TrackMods(map[ModKey]ModSpec{}, 5)
		return m.Position
	}
	if p := run(true, false); p != ([3]float64{}) {
		t.Fatalf("the frozen tick moved to %v", p)
	}
	ref := testMover() // the client's step: the same frames 1 to 4 under the mod, and frame 5 without it
	ref.TrackMods(map[ModKey]ModSpec{{1, 1, 1}: {Index: timeScaleMod, Op: OpSet, Value: 0}}, 0)
	for f := 1; f < 5; f++ {
		walk(ref, f)
	}
	ref.TrackMods(map[ModKey]ModSpec{}, 4)
	walk(ref, 5)
	if got := run(true, true); !near(got, ref.Position) || got == ([3]float64{}) {
		t.Fatalf("tick run again at the hold's end: %v, want the step without the mod %v", got, ref.Position)
	}
	if got := run(false, true); got != ([3]float64{}) {
		t.Fatalf("a networked mod was left out of the tick run again: %v", got)
	}
}
