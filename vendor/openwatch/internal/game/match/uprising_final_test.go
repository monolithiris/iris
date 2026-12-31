// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

// The Normal yard asks for a 0x196B Bastion from the point tagged 0x3B2 (0xE05 n36). Its one pawn uses the first result of
// 0xD1C n7, but the 5 m search has fewer than ten qualifying sample regions. The pawn must still reach the client.
func TestUprisingFinalYardMakesItsFirstBastion(t *testing.T) {
	a := startFinalObjective(t)
	p := a.m.players[0]
	a.m.combat.SetInvincible(p.body, nil, true)
	const bastionBody, yardController = 0x04000000000001FD, 0x040000000000196B
	for waited := 0.0; waited < 12; waited += 0.5 {
		a.run(0.5)
		for e := range a.m.madeSet().Each() {
			if e.Definition != yardController || e.Pawn == 0 {
				continue
			}
			pawn := a.m.made.Get(e.Pawn)
			if pawn == nil || pawn.Definition != bastionBody {
				t.Fatal("the final-yard controller has no Bastion pawn")
			}
			for _, update := range a.boxes[p].entities {
				if update.Entity == pawn.ID && update.Op == world.OpCreate {
					return
				}
			}
		}
	}
	for _, inst := range a.m.mode.Comp.Instances() {
		if inst.Graph.Index != 0xD1C || inst.Context(nil).Var(expr.InstanceScope, 8398) != (expr.Asset{GUID: 0x02E0000000000015}) {
			continue
		}
		ctx := inst.Context(nil)
		t.Logf("Bastion wave around %v tried %v times and created %v pawns", ctx.Var(expr.InstanceScope, 9465),
			ctx.Var(expr.InstanceScope, 8301), ctx.Var(expr.InstanceScope, 889))
	}
	t.Fatal("the viewer never received the first final-yard Bastion")
}

// Catches: a mission that could not be won. 0xD1C n47 tags each final-objective OR14 with 0x373 from the mode's graph; 0xE05 finds
// the tagged bodies to set how many it must kill (n5, n8, n44). A tag given by a mode graph stayed in the mode's own list, which the
// entity search does not read, so the kill target was never set and no number of kills ended the mission.
func TestUprisingFinalObjectiveIsWonByKillingItsOR14s(t *testing.T) {
	a := startFinalObjective(t)
	const or14 uint64 = 0x1498
	for elapsed := 0.0; elapsed < 180 && !a.m.over(); elapsed += 1 {
		a.run(1)
		for e := range a.m.madeSet().Each() {
			if e.Definition&0xFFFFFF == or14 && !e.Died() {
				a.m.scriptHealth(e.ID, -1000000)
				break
			}
		}
	}
	team, named := a.m.wonBy()
	if !a.m.over() || !named || team != 0 {
		t.Fatalf("over %v winner %d (%v), want the players' team 0", a.m.over(), team, named)
	}
}

// startFinalObjective plays the opening and moves 0xD47 on to the final objective (0xE05).
func startFinalObjective(t *testing.T) *bench {
	t.Helper()
	a, _ := uprisingBench(t, true)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	for range 4 {
		a.m.mode.Comp.SendMessage(uprisingNextObjective, nil, 0)
		a.run(1)
	}
	if a.m.mode.Comp.Running(0xE05) == nil {
		t.Fatal("0xE05 is not running")
	}
	return a
}

func TestUprisingSecondOR14UsesItsGuardMarkersPosition(t *testing.T) {
	a := startFinalObjective(t)
	p := a.m.players[0]
	a.m.combat.SetInvincible(p.body, nil, true)
	p.mover.Relocate([3]float64{-159.896, 0.071, 45.111})
	const or14 = 0x0400000000001498
	var first uint32
	for until := a.now + 15; a.now < until; {
		a.run(0.25)
		for unit := range a.m.madeSet().Each() {
			if unit.Definition != or14 || unit.Died() {
				continue
			}
			if first == 0 {
				first = unit.ID
				a.m.scriptHealth(first, -1000000)
				continue
			}
			if unit.ID == first {
				continue
			}
			controller := a.unitControl(unit)
			if controller == nil {
				t.Fatal("second OR14 has no controller")
			}
			guard := controller.Component().Running(0xDFB)
			if guard == nil {
				continue
			}
			ctx := guard.Context(nil)
			marker := expr.ToEntity(ctx.Var(expr.InstanceScope, 9451))
			center, known := (objectHost{a.m}).PlaceOf(marker)
			if !known {
				t.Fatalf("the guard script points at an unknown marker %08X", marker)
			}
			want := expr.Vec3{X: expr.F32(center[0]), Y: expr.F32(center[1]), Z: expr.F32(center[2])}
			if got := ctx.Var(expr.InstanceScope, 1629); got != want {
				t.Fatalf("guard envelope is centered at %v, want marker %08X at %v", got, marker, want)
			}
			start := a.unitFeet(unit)
			p.mover.Relocate([3]float64{-120.78125, -1.224609375, 14.7626953125})
			for deadline := a.now + 8; a.now < deadline; {
				a.run(0.25)
				if goal := a.m.madeGoals[unit.ID]; goal != nil && goal.ok && unitDist(start, a.unitFeet(unit)) > 1 {
					return
				}
			}
			t.Fatal("the second OR14 never moved toward its guard area when the player entered it")
		}
	}
	t.Fatal("the second OR14 never began its guard script")
}

// The final yard's OR14s go to their markers and its Bastions to their posts, with every player out of their sight (0x3B2's corner).
// Catches: a walk to a marker refused for want of a line to the target (0x0DFB n26: m_requiresLOS with no m_rejectFailure), which
// left the last two OR14s at their spawn, and a marker's post (0x24B4 of a placeable that runs no graph) lost by the map reader,
// which left each Bastion where it was made and out of its Sentry configuration (#1216 2).
func TestUprisingsYardUnitsWalkToTheirPosts(t *testing.T) {
	inlineOffTick = true
	t.Cleanup(func() { inlineOffTick = false })
	a := startFinalObjective(t)
	p := a.m.players[0]
	a.m.combat.SetInvincible(p.body, nil, true)
	const or14, bastion, sentry = 0x0400000000001498, 0x04000000000001FD, 2
	made := map[uint32][3]float64{}
	var last []uint32 // the OR14s, in the order they came
	walked := func(id uint32) float64 { return across(a.placeOf(id), made[id]) }
	took := false
	for until := a.now + 60; a.now < until; {
		p.mover.Relocate([3]float64{-123.1, 1.6, -13.6})
		a.run(0.25)
		for e := range a.m.madeSet().Each() {
			if e.Died() || e.Definition != or14 && e.Definition != bastion {
				continue
			}
			if _, seen := made[e.ID]; !seen {
				made[e.ID] = a.placeOf(e.ID)
				if e.Definition == or14 {
					last = append(last, e.ID)
				}
			}
			if e.Definition == bastion {
				v := e.Script().Comp.EntityVar(1216, false)
				took = took || v != nil && v.Value() != nil && expr.Float(v.Value()) == sentry
			}
		}
		if len(last) > 0 && len(last) < 4 {
			a.m.scriptHealth(last[len(last)-1], -1000000)
		}
		if len(last) == 4 && walked(last[2]) > 10 && walked(last[3]) > 10 && took {
			return
		}
	}
	for i, id := range last {
		t.Logf("OR14 %d went %.1f m from where it was made", i+1, walked(id))
	}
	t.Errorf("%d OR14s came, a Bastion took its Sentry configuration: %v", len(last), took)
}
