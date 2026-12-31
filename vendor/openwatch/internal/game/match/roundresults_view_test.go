// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Control's round results 0xC35 ("ROUND 1 COMPLETE" and the score, its client-only presenters) run while the mode graph 0xEC2
// holds state 86 (n220, STUStatescriptStateSubScript under the 10.9 s Wait n148 of the round's end); when the Wait ends the server destroys the
// child and the client must drop it too, or its presenters hold the screen for the rest of the match (PR #110: "stuck on the
// Round 1 Complete screen"; live p110 run on Nepal: the DLL's scriptsync started 0xC35 instance 9 at the round's end and never
// stopped it while the server went on to the next round). The client view must hold 0xC35 during the round's end and not two
// seconds into the next setup. Nepal Control with team 0's hero kept on the round's point, its meter moved to 95 once held.
func TestTheClientDropsTheRoundResultsAtTheNextRound(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapNepal, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Nepal in the map list")
	}
	const roundResults = 0xC35
	game.Placeables = enteredOf(t, game.MapGUID, game.ModeGUID)
	a := newBenchWith(t, game, nil)
	blue := a.join(1, "blue", 0)
	view := viewOf(t, a, blue)
	ps := []*Player{blue, a.join(2, "red", 1)}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, chargeHero)
	}
	seen := map[*Player]int{}
	step := func() {
		a.step()
		ackMode(a, seen, ps...)
	}
	held := false
	for i := 0; i < 62*400 && !a.m.Finished(); i++ {
		st := modeStage(a)
		if st != stageBetween {
			a.skipIdle(ps[0], 1, stageSetup)
		}
		if st == stageRound && !held {
			if pt := activePoint(a); pt != nil && ps[0].hasBody {
				at, _, _ := pt.Pose()
				ps[0].mover.Relocate(at)
			}
			if modeNum(a, controlOwner) == 0 && modeNum(a, controlMeter0) < 95 {
				a.m.modePlay.mode.Comp.Set(controlMeter0, float64(95))
			}
		}
		step()
		if !held && modeStage(a) == stageBetween {
			for k := 0; k < 62; k++ {
				step()
			}
			if view.Instance(GameModeEntity, roundResults) == 0 {
				t.Fatalf("a second into the round's end the client holds no instance of the round results %04X", roundResults)
			}
			held = true
		}
		if held && modeStage(a) == stageSetup {
			for k := 0; k < 124; k++ {
				step()
			}
			if inst := view.Instance(GameModeEntity, roundResults); inst != 0 {
				t.Fatalf("two seconds into the next round's setup the client still holds the round results %04X (instance %d)", roundResults, inst)
			}
			return
		}
	}
	t.Fatalf("no round's end and next setup (stage %d, round results seen %v)", modeStage(a), held)
}
