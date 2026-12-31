// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/gamehost"
)

// eichenwaldeOnPoint is a playing Eichenwalde Hybrid match with one player of the team on Reaper, and point A (the one runner
// of the control point's graph there) with its zone's boxes.
func eichenwaldeOnPoint(t *testing.T, team int) (*bench, *Player, *mapobjs.Runner) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Eichenwalde hybrid in the map list")
	}
	a := newBenchCard(t, game, 0xED, serverOnly(nil))
	p := a.join(1, "Tester", team)
	a.spawn(p)
	a.pick(p, guidname.HeroReaper)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	for i := 0; i < 120*62 && !a.m.modePlay.playing; i++ {
		a.skipIdle(p, stageSetup)
		a.step()
	}
	if !p.hasBody || !a.m.modePlay.playing {
		t.Fatal("no Reaper body in a playing match")
	}
	var point *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Instance(controlPointGraph) != nil {
			point = r
		}
	}
	if point == nil {
		t.Fatal("no control point on Eichenwalde")
	}
	return a, p, point
}

func inZone(a *bench, point *mapobjs.Runner, feet [3]float64) bool {
	return graph.ContainedIn(searchWorld{a.m}.Volume(point.Entity()), [3]float64{feet[0], feet[1] + zoneHeight, feet[2]})
}

// Catches: Objective Kills counted only while a graph raised objective time (2026-11-17, match CF63: a defender's Death Blossom
// on Eichenwalde A killed four attackers and counted one). The point's 41 and 42 run only while it is contested, and of the
// four bots only the first stood in the point's zone (the live places, the other three just past the box's side), so with its
// death the contest ended and the defender, still on the point, had no time event for the next three kills. Being on the point
// is the point's own list of the bodies in its zone (0xE8E 9836/9837, kept by the aura 0xF00 on each body): the defender alone
// on it is on the objective. Off the point (once the owners' list let him go) his kill is not an objective kill.
func TestObjectiveKillsCountByThePointsListOfBodies(t *testing.T) {
	t.Parallel()
	a, p, point := eichenwaldeOnPoint(t, 0) // team 0 holds point A
	at, _, _ := point.Pose()
	places := [][3]float64{{5.3, 5.9, -70.8}, {4.3, 5.9, -70.4}, {3.4, 6.0, -70.0}, {2.5, 6.0, -69.6}} // match CF63's bots
	for i, q := range places {
		if in := inZone(a, point, q); in != (i == 0) {
			t.Fatalf("bot place %v in the zone: %v, want %v", q, in, i == 0)
		}
	}
	if err := a.m.Teleport(p, at); err != nil {
		t.Fatal(err)
	}
	a.run(1)
	var bots []*Player
	for i := range places {
		info, err := a.m.SpawnBot(p, guidname.HeroZenyatta, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true,
			Place: &gamehost.BotPlace{Ahead: 2.5, Right: float64(i) - 1.5}})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				bots = append(bots, b)
			}
		}
	}
	for i := 0; i < 10*62 && !allBodied(bots); i++ {
		a.step()
	}
	stand := at
	a.onTick = func() {
		if p.hasBody {
			p.mover.Relocate(stand)
		}
		for i, b := range bots {
			if b.hasBody && !a.m.combat.IsDead(b) {
				b.mover.Relocate(places[i])
			}
		}
	}
	a.run(2)
	listed := func(id int) int {
		arr, _ := compVar(point.Comp, id).(expr.Array)
		return len(arr)
	}
	if listed(9836) != 1 || listed(9837) != 1 || !expr.Truthy(compVar(point.Comp, 0x2690)) {
		t.Fatalf("point lists 9836 %d, 9837 %d, contest %v: want the defender and one attacker, contested", listed(9836), listed(9837),
			compVar(point.Comp, 0x2690))
	}
	kills := func() float64 { return p.stats.Value(guidname.StatObjectiveKills) }
	for i, b := range bots[:3] {
		if !a.m.combat.Kill(b, p) {
			t.Fatalf("kill %d refused", i)
		}
		a.run(0.4)
		if got := kills(); got != float64(i+1) {
			t.Fatalf("after kill %d on the point (contested: %v): %v objective kills, want %d", i, i == 0, got, i+1)
		}
	}
	if expr.Truthy(compVar(point.Comp, 0x2690)) {
		t.Fatal("the point is still contested with no attacker in its zone")
	}
	stand = [3]float64{at[0] + 30, at[1], at[2] + 30}
	a.run(8)
	if p.stats.OnObjective(a.m.tick) || listed(9836) != 0 {
		t.Fatalf("8 s off the point: on the objective %v, 9836 holds %d", p.stats.OnObjective(a.m.tick), listed(9836))
	}
	if !a.m.combat.Kill(bots[3], p) {
		t.Fatal("last kill refused")
	}
	a.run(0.4)
	if got := kills(); got != 3 {
		t.Fatalf("a kill off the point of a bot off the point: %v objective kills, want 3", got)
	}
}

// The attackers' player who takes point A is on it until the capture, when the point's lists empty with him still standing in
// its zone; then the cart that starts there lists him in its reach (0x1225 6815) and lets him go once it rolls away from where
// he stays.
func TestTheObjectivesListsFollowThePointAndThenTheCart(t *testing.T) {
	t.Parallel()
	a, p, point := eichenwaldeOnPoint(t, 1)
	var cart *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Instance(a.m.deps.Names.Objective().PayloadGraph) != nil {
			cart = r
		}
	}
	if cart == nil {
		t.Fatal("no cart on Eichenwalde")
	}
	at, _, _ := point.Pose()
	a.onTick = func() {
		if p.hasBody {
			p.mover.Relocate(at)
		}
	}
	pushers := func() int {
		v := cart.Instance(a.m.deps.Names.Objective().PayloadGraph).FindVar(expr.InstanceScope, a.m.deps.Names.Objective().PayloadBodies[0], false)
		if v == nil {
			return 0
		}
		arr, _ := v.Value().(expr.Array)
		return len(arr)
	}
	captured, pushed, left := false, false, false
	for s := 0; s < 60 && !left; s++ {
		a.run(1)
		arr, _ := compVar(point.Comp, 9837).(expr.Array)
		on := p.stats.OnObjective(a.m.tick)
		switch {
		case !captured && len(arr) == 1:
			if !on {
				t.Fatalf("t+%ds: taking the point, not on the objective", s)
			}
		case !captured:
			captured = true
		case pushers() > 0:
			pushed = true
			if !on {
				t.Fatalf("t+%ds: listed by the cart, not on the objective", s)
			}
		case pushed:
			left = true
			if a.run(0.5); p.stats.OnObjective(a.m.tick) {
				t.Fatalf("t+%ds: the cart rolled away, still on the objective", s)
			}
		}
	}
	if !captured || !pushed || !left {
		t.Fatalf("captured %v, by the cart %v, cart gone %v", captured, pushed, left)
	}
}
