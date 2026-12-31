// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
)

// pointGoal is where objectivePoint puts a point's goal: the middle of its zone's first box, its place when it has no area.
func pointGoal(r *mapobjs.Runner) [3]float64 {
	at := r.Position // its area's middle, at its own height
	if len(r.Area) > 0 {
		at[0], at[2] = r.Area[0].Centre[0], r.Area[0].Centre[2]
	}
	return at
}

// An Assault filler's goal is the point the mode's current phase end names (mode.phase_end 0x2937), not the nearest point: on
// Hanamura (QP, 1 v 1) A is the goal while it stands; with the attacker kept on A until it falls (0xF4A n152 / n129 name the next
// phase end), the goal moves to B. Catches: objectivePoint picking the nearest live point, which sent a defender standing near B there
// before A fell (ai4: Hanamura fillers stuck ~12.7 m from the point).
func TestAnAssaultFillerGoesToPointAFirstAndToBAfterAFalls(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapHanamura, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Skip("no Hanamura in the map list")
	}
	a := newBenchWith(t, game, nil)
	ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range ps {
		a.spawn(p)
		a.pick(p, chargeHero)
	}
	attacker := ps[expr.ToInt(modeVar(a.m.modePlay.mode, modeAttacking), 1)]
	var stand *mapobjs.Runner
	a.onTick = func() {
		if stand != nil && attacker.hasBody {
			attacker.mover.Relocate(stand.Position)
		}
	}
	const tick = 1.0 / 62
	var first, second *mapobjs.Runner
	now := 0.0
	for now < 600 && !a.m.Finished() && second == nil {
		a.step()
		now += tick
		if modeStage(a) != stageRound {
			continue
		}
		end, _ := modeVar(a.m.modePlay.mode, modePhaseEnd).(expr.Entity)
		var cur *mapobjs.Runner
		for _, r := range controlPoints(a) {
			if r.Entity() == end.ID {
				cur = r
			}
		}
		if cur == nil {
			continue
		}
		for _, p := range ps {
			if goal, ok := a.m.objectivePoint(p); !ok || goal != pointGoal(cur) {
				t.Fatalf("%.1f s: %s's goal is %v (found %v), want the phase end's point at %v", now, p.name, goal, ok, pointGoal(cur))
			}
		}
		switch {
		case first == nil:
			first = cur
		case cur != first:
			second = cur
		}
		stand = cur
	}
	if first == nil || second == nil {
		t.Fatalf("after %.1f s: point A unlocked %v, point B after it %v", now, first != nil, second != nil)
	}
	t.Logf("A %08X, then B %08X at %.1f s", first.Entity(), second.Entity(), now)
}
