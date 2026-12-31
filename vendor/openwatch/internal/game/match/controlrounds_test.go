// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The variables of Control's mode graph 0xEC2 and its point graph 0xE8E.
const (
	controlPointGraph  = 0xE8E
	controlRoundIndex  = 0x27A2 // the round's point index into 0x27B4
	controlScore0      = 0x13E4 // team 0's rounds won; team 1's follows
	controlMeter0      = 0x1330 // team 0's percentage; team 1's follows
	controlOwner       = 0x1332 // the team holding the point
	controlTimer       = 0x517
	controlLock        = 0x27AC // the round's lock the point takes from the mode's 0x79E
	controlRoundPoints = 0x27B4 // the points by round tag (A 0x41B, B 0x41C, C 0x41D)
	stageBetween       = stageRoundEnd
	stageSetup         = 2
)

func compVar(c *runtime.Component, id int) expr.Value {
	if c == nil {
		return nil
	}
	if v := c.EntityVar(id, false); v != nil {
		return v.Value()
	}
	for _, in := range c.Instances() {
		if v := in.FindVar(expr.InstanceScope, id, false); v != nil {
			return v.Value()
		}
	}
	return nil
}

func controlPoints(a *bench) []*mapobjs.Runner {
	var out []*mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Instance(controlPointGraph) != nil {
			out = append(out, r)
		}
	}
	return out
}

// activePoint is the point holding the mode's state message 0x79E (the round's point).
func activePoint(a *bench) *mapobjs.Runner {
	mode := a.m.modePlay.mode
	arr, _ := compVar(mode.Comp, controlRoundPoints).(expr.Array)
	idx := expr.ToInt(compVar(mode.Comp, controlRoundIndex), -1)
	if idx < 0 || idx >= len(arr) {
		return nil
	}
	e, _ := arr[idx].(expr.Entity)
	for _, r := range controlPoints(a) {
		if r.Entity() == e.ID {
			return r
		}
	}
	return nil
}

func modeNum(a *bench, id int) float64 { return expr.ToFloat(compVar(a.m.modePlay.mode.Comp, id), 0) }

// A Control match plays its rounds as its mode graph 0xEC2 says, judged on Ilios with one hero a team and team 0's hero kept on
// the round's point (the point the mode's 0x27B4[0x27A2] names). MEASURED in the graph and its point's 0xE8E (
// game/modes/control.md sections 2, 3, 8; gdump EC2): the point is locked for the round's first 30 s (ChaseVar of 0x517 holding
// 0x27AC, sent to the point by 0x79E); a lone hero takes it and its team's meter 0x1330 climbs at 0x90C = 0.8333 a second; at 99
// with the point held the round is won (n128: 0x1330 < 99 || (!0xD40 && !0x48A8)) unless overtime 0xD40 holds: the Stack n191
// under n186 ((0x1B3B > 0) && (0x1B3E || 0x1B3F)), 0x1B3E / 0x1B3F set by n172 / n171 at 99 % on the held point, the fuse 0x1B3B
// refilled toward 0x1B40 = 5 (n185, n189) while the round point's 0x2690 / 0x2694 holds (n177, n176, n188) and burning out
// otherwise (n196); the round's end (stage 4) lasts 10.9 s
// and opens the next round (stage 2) on another point; Score To Win 0x2295 = 2 (default; Quick Play 0x0FD...30 leaves it,
// Competitive 0x0FD...31 sets 2 with Competitive Rules 0x2548) ends the match at stage 5 with the winner, and its players go back
// to the menu. Overtime (a contested point at 99 %) is judged by TestControlOvertimeHoldsWhileThePointIsContested.
func TestAControlMatchPlaysItsRoundsToTheEnd(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, serverOnly(nil))
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	heroes := [...]uint64{guidname.HeroAna, chargeHero}
	for i, p := range ps {
		a.spawn(p)
		a.pick(p, heroes[i])
	}
	var stand *mapobjs.Runner
	a.onTick = func() {
		if stand == nil {
			return
		}
		at, _, _ := stand.Pose()
		if ps[0].hasBody {
			ps[0].mover.Relocate(at)
		}
	}
	const tick = 1.0 / 62
	var stage3At, unlockAt, ownAt, wonAt, round2At float64
	var bodiesAtWin [2]uint32
	var round2Cut bool
	now := 0.0
	firstIdx := -1
	for now < 900 && !a.m.Finished() {
		// the countdowns not judged: the first assemble and setup, round 2's setup once its start was checked, the match's end
		if stage3At == 0 {
			a.skipIdle(ps[0], 1, stageSetup)
		} else if round2At != 0 {
			a.skipIdle(ps[0], stageSetup, stageMatchOver)
		}
		a.step()
		now += tick
		st := modeStage(a)
		switch {
		case st == stageRound && stage3At == 0:
			stage3At = now
		case st != stageRound:
			stand = nil
		}
		if st == stageRound {
			stand = activePoint(a)
			if stand == nil {
				t.Fatalf("stage 3 at %.1f s with no round point (0x27A2 %v)", now, compVar(a.m.modePlay.mode.Comp, controlRoundIndex))
			}
			if unlockAt == 0 && compVar(stand.Comp, controlLock) == expr.Value(false) {
				unlockAt = now
			}
			if ownAt == 0 && modeNum(a, controlOwner) == 0 {
				ownAt = now
			}
			// round 2's climb is the countdown round 1 already judged (ownAt -> wonAt below): once team 0 holds round 2's point,
			// its meter is moved to 90 so the graph's own climb plays the last 9 points, its win at 99 (n128), the score of 2 and
			// stage 5 (rg1: the second 119 s climb was a third of this test's wall time)
			if round2At != 0 && !round2Cut && modeNum(a, controlOwner) == 0 {
				round2Cut = true
				if modeNum(a, controlMeter0) < 90 {
					a.m.modePlay.mode.Comp.Set(controlMeter0, float64(90))
				}
			}
		}
		if wonAt == 0 {
			if firstIdx < 0 && st == stageRound {
				firstIdx = expr.ToInt(compVar(a.m.modePlay.mode.Comp, controlRoundIndex), -1)
			}
			if st == stageBetween {
				wonAt = now
				if got := modeNum(a, controlScore0); got != 1 {
					t.Fatalf("round won at %.1f s with team 0's score %v, want 1", now, got)
				}
				shares := [...]float64{0.85, 1}
				for i, p := range ps {
					bodiesAtWin[i] = p.body
					p.bodyScript.SetUltCharge(shares[i] * p.bodyScript.UltCost())
					if ultCharge(p.bodyScript) <= 0 {
						t.Fatalf("%s had no charge to reset", p.name)
					}
				}
			}
		} else if round2At == 0 && st == stageSetup {
			round2At = now
			if d := now - wonAt; d < 10.4 || d > 11.6 {
				t.Errorf("the next round began %.1f s after the round was won, want the graph's 10.9 s", d)
			}
			if idx := expr.ToInt(compVar(a.m.modePlay.mode.Comp, controlRoundIndex), -1); idx == firstIdx || idx < 0 {
				t.Errorf("the second round is on point index %d, the first was on %d: want another point", idx, firstIdx)
			}
			// 0xEC2 n143 orders each body back. Its 0x1CB requests a spawn and resets the scripts (n163, n76, n71).
			for i, p := range ps {
				if !p.hasBody || p.body == bodiesAtWin[i] {
					t.Errorf("%s was not respawned at the round change (0x5D1): body %08X, at the win %08X", p.name, p.body, bodiesAtWin[i])
					continue
				}
				if !a.m.hasRoom(p.team) || !a.m.inServedRoom(p.team, p.mover.Position) {
					t.Errorf("%s stands at %v after the round change, not in a spawn room serving team %d", p.name, p.mover.Position, p.team)
				}
				if got := ultCharge(p.bodyScript); got != 0 {
					t.Errorf("%s starts round two with ultimate charge %v, want 0", p.name, got)
				}
			}
		}
	}
	if stage3At == 0 || unlockAt == 0 || ownAt == 0 {
		t.Fatalf("round 1: stage 3 at %.1f, unlock at %.1f, point taken at %.1f", stage3At, unlockAt, ownAt)
	}
	if d := unlockAt - stage3At; d < 29 || d > 31 {
		t.Errorf("the point unlocked %.1f s into the round, want 30 s", d)
	}
	if d := ownAt - unlockAt; d < 6 || d > 10 {
		t.Errorf("a lone hero took the unlocked point in %.1f s, want about 8 s (0x268C[0] / capture time)", d)
	}
	if wonAt == 0 || round2At == 0 {
		t.Fatalf("round won at %.1f s, round 2 at %.1f s", wonAt, round2At)
	}
	// the meter 0x1330 climbs 0.8333 a second (0x90C) from the take to 99: about 119 s
	t.Logf("round 1: taken %.1f s after the unlock, won %.1f s after the take", ownAt-unlockAt, wonAt-ownAt)
	if d := wonAt - ownAt; d < 112 || d > 126 {
		t.Errorf("round 1 was won %.1f s after its point was taken, want the meter's climb to 99 at 0.8333 a second (about 119 s)", d)
	}
	if !round2Cut {
		t.Errorf("team 0 never held round 2's point")
	}
	if modeStage(a) != stageMatchOver || !a.m.over() || modeNum(a, controlScore0) != 2 {
		t.Fatalf("after the second round: stage %d, over %v, score %v (want stage 5, over, 2)", modeStage(a), a.m.over(), modeNum(a, controlScore0))
	}
	if w, named := a.m.wonBy(); !named || w != 0 {
		t.Errorf("the match's winner is %d (named %v), want team 0", w, named)
	}
	if !a.m.Finished() {
		t.Errorf("the match's end was not played: its players did not go back to the menu")
	}
}
