// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/script/expr"
)

// Catches: Reinhardt's Barrier Field drawn where it was raised while he walks with it (user report 2026-10-31): the server holds
// the barrier 0x11A on his bone 0x8C (graph 0x96 n5's Attach) and its collision followed him, but its movement record, from
// which the client draws an entity with the heroes' movement component STUMirroredAnimComponent (madeMovements), went only in its standing
// turn (every frame of its first second, then once a second). Its records are held in his bone 0x8C frame as the client's own
// Attach holds a movement state (madeHeldRecord: parent = his body, sub-index = the bone, place = the offset), so the client
// carries it with him and with every turn his pose gives the bone (rb1: the aim pitch). Fails without madeHeldRecord.
func TestReinhardtsBarrierRecordFollowsHimEveryFrame(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Reinhardt"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{10, 0, 0})
	s.drive(0.3, actor{a, steady(input{})}, actor{foe, steady(input{})})
	hold := input{buttons: btnSecondary, held: true}
	step := func(in input) { s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})}) }
	for i := 0; i < 90; i++ { // raise it and stand past its first second of records
		step(hold)
		s.a.m.RemoteMovements(a)
	}
	var barrier uint32
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x11A && !e.Gone() {
			barrier = e.ID
		}
	}
	if barrier == 0 {
		t.Fatal("no barrier 0x11A 1.5 s after Reinhardt raised it")
	}
	walk := hold
	walk.forward = 127
	var start, bodyStart [3]float64
	moved, stale, told := 0, 0, 0
	for i := 0; i < 60; i++ {
		var before [3]float64
		for _, e := range s.madeAll() {
			if e.ID == barrier {
				before = [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
			}
		}
		if i == 0 {
			start, bodyStart = before, a.mover.Position
		}
		step(walk)
		var at [3]float64
		for _, e := range s.madeAll() {
			if e.ID == barrier {
				at = [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
			}
		}
		for _, u := range s.a.m.RemoteMovements(a) {
			if u.Entity == barrier && u.Movement != nil {
				told++
				if p := u.Movement.Parent; p == nil || p.Entity != a.body || p.Key != 0x8C || u.Movement.Position != [3]float64{0, 0, float64(float32(0.2))} {
					stale++
				}
			}
		}
		if at != before {
			moved++
		}
	}
	var end [3]float64
	for _, e := range s.madeAll() {
		if e.ID == barrier {
			end = [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
		}
	}
	if d := math.Hypot(end[0]-start[0], end[2]-start[2]); d < 0.5 {
		t.Fatalf("the barrier moved %.2f m on the server in 1 s of walking (from %v to %v, body from %v to %v)", d, start, end, bodyStart, a.mover.Position)
	}
	if moved == 0 || stale > 0 {
		t.Fatalf("the barrier moved in %d frames; %d of its %d records not held in Reinhardt's bone 0x8C frame at (0, 0, 0.2)", moved, stale, told)
	}
}

// Catches: Reinhardt's first Barrier Field raise of a life without the BARRIER FIELD bar (F-2462), and the HP arc missing
// while he holds the barrier (issue #133). The HUD is the client-only subscript 0x2151: its n4 (StateGameMessageEntry
// 0x104E) begins the presenters n0 (arc) and n1 (bar) only in its receiving subgraph. The only sender of 0x104E in
// Reinhardt's graphs is 0x95 n135 (state 58), begun by entry n3 through SubScript n134, so on from spawn, with 0x863 =
// (#38 != 0) and #38 among its m_remoteSyncVars_Prereqs. Held back until the Pet wrote #38, n135 began the presenters at
// the raise, and the stock client builds the bar's view on its first begin for about 1.2 s (live uxp probe 2026-12-08: bar
// attached to view model #10964 at once, first shown 1.5 s into a held raise, 0.4 s into the second), so a short first
// raise showed no bar. #133: started with #38 never sent, the client did not take the raise. So #38 reaches the client
// (0, no barrier) before n135, n135 runs from spawn, and #38 carries the barrier at the raise and 0 at the drop.
func TestReinhardtsBarrierMessageStartsWhenTheBarrierIsRaised(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	view := viewOf(t, s.a, p)
	s.a.spawn(p)
	s.a.pick(p, heroNamed(t, "Reinhardt"))
	drive := ackedDrive(s, p)
	drive(1, nil)
	if !view.State(p.body, 0x95, 58) {
		t.Fatal("idle: 0x95 n135 off at the client before the first raise: the barrier HUD is first built at the raise")
	}
	if v := view.Var(p.body, 0x95, 38); v == nil || expr.Float(v) != 0 {
		t.Fatalf("idle: the client holds #38 = %v, want 0 (n135's prerequisite, no barrier)", v)
	}
	var on []clientview.Edge
	for _, e := range view.Edges(p.body, 0x95, 58) {
		if e.On {
			on = append(on, e)
		}
	}
	if len(on) != 1 {
		t.Fatalf("idle: n135 went on %d times at the client, want once from spawn", len(on))
	}
	raised := false
	for i := 0; i < 30 && !raised; i++ {
		drive(0.016, &input{buttons: btnSecondary})
		barrier, isEntity := view.Var(p.body, 0x95, 38).(expr.Entity)
		raised = isEntity && barrier.ID != 0
	}
	if !raised {
		t.Fatal("#38 (the barrier entity) never reached the client in 0.5 s of a held barrier")
	}
	if !view.State(p.body, 0x95, 58) {
		t.Fatal("raised: 0x95 n135 off at the client: no barrier health on the HUD while held")
	}
	drive(1, nil)
	if v := view.Var(p.body, 0x95, 38); v == nil || expr.Float(v) != 0 {
		t.Fatalf("dropped: the client holds #38 = %v, want 0 (n52)", v)
	}
	if !view.State(p.body, 0x95, 58) {
		t.Fatal("dropped: 0x95 n135 off at the client: it runs for the whole life from entry n3")
	}
}
