// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
)

// A filler's goal in a Control round is the round's point (the mode's control.round_points[control.round], 0xEC2's 0x79E n225/n226/n295 target),
// also when a past round's point still holds the open lock its round's 0x79E left (0x27AC false) and stands nearer: ai8's cm9
// Control run 1 kept both teams on round 1's point because the two open points tied and the nearer won.
func TestControlFillerGoalIsTheRoundsPointNotAPastOpenOne(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, nil)
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, chargeHero)
	}
	const tick = 1.0 / 62
	var round *mapobjs.Runner
	for now := 0.0; now < 300 && round == nil; now += tick {
		a.step()
		if modeStage(a) == stageRound {
			round = activePoint(a)
		}
	}
	if round == nil {
		t.Fatal("no round point within 300 s")
	}
	var past *mapobjs.Runner
	for _, r := range controlPoints(a) {
		if r != round {
			past = r
			break
		}
	}
	if past == nil {
		t.Fatal("Ilios has one control point")
	}
	lock := a.m.deps.Names.ControlLock()
	round.Comp.Set(lock, false)
	past.Comp.Set(lock, false)
	p := ps[0]
	if !p.hasBody {
		t.Fatal("team 0's hero has no body")
	}
	p.mover.Relocate(pointGoal(past))
	got, ok := a.m.objectivePoint(p)
	if !ok {
		t.Fatal("no objective point")
	}
	if want := pointGoal(round); got != want {
		t.Fatalf("goal %v (past point %v), want the round's point %v", got, pointGoal(past), want)
	}
}
