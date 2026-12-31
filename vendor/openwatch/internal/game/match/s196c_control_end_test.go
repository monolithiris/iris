// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
)

// s196c: the admin steps of tools/autotest/s196b_control_slowmo.txt end a Control round on Nepal. The live run of 2026-11-09 22:50
// wrote both meters (0x1330 / 0x1331 = 95) 20 s into the round: the point is locked for the round's first 30 s (0x517 holding
// 0x27AC), the meters were still unset (nil: no team had taken it) and only the owner's meter climbs (0x90C), so the round never
// ended; and the admin act wrote an entity variable while the meters are 0xEC2's instance variables (0x1330 the output of its
// ChaseVar n130), so even after the capture the write was read by nothing. MEASURED here: a lone hero standing on the round's point from the scenario's teleport (5.7 s in) takes it once it unlocks
// (about 8 s alone, 0x268C[0] / 0x306B); both meters written 42 s into the round then end it (owner's meter 95 -> 99 at 0.8333 a
// second) in about 6 s, stage 4 with its slow motion.
func TestS196cAdminMeterWritesAfterTheCaptureEndTheControlRound(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapNepal, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Nepal in the map list")
	}
	a := newBenchWith(t, game, serverOnly(nil))
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, chargeHero)
	}
	var stand *mapobjs.Runner
	a.onTick = func() {
		if stand != nil && ps[1].hasBody {
			at, _, _ := stand.Pose()
			ps[1].mover.Relocate(at)
		}
	}
	const (
		onPoint = 5.7  // the scenario's second nearest teleport (s after stage 3)
		write   = 42.0 // the scenario's modevar lines
	)
	roundTick, wrote, endTick := -1, false, -1
	for i := 0; i < 62*200 && endTick < 0 && !a.m.Finished(); i++ {
		if modeStage(a) < stageRound {
			a.skipIdle(ps[0], 1, stageSetup)
		}
		a.step()
		st := modeStage(a)
		if st == stageRound && roundTick < 0 {
			roundTick = a.m.tick
		}
		if roundTick < 0 {
			continue
		}
		in := float64(a.m.tick-roundTick) / 62.5
		if st == stageRound && in >= onPoint {
			stand = activePoint(a)
		}
		if !wrote && in >= write {
			wrote = true
			for _, id := range []int{controlMeter0, controlMeter0 + 1} {
				if _, err := a.m.SetModeVar(ps[1], id, 95); err != nil {
					t.Fatal(err)
				}
			}
		}
		if st == stageBetween {
			endTick = a.m.tick
		}
	}
	if !wrote || endTick < 0 {
		t.Fatalf("no round end: round began at tick %d, meters written %v", roundTick, wrote)
	}
	after := float64(endTick-roundTick)/62.5 - write
	t.Logf("stage 4 %.1f s after the meter writes (%.1f s into the round)", after, after+write)
	if after > 8 {
		t.Errorf("stage 4 %.1f s after the writes, want under 8 (95 -> 99 at 0.8333 a second)", after)
	}
}
