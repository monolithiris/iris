// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

// Catches: a revive that leaves its player's client on the body that died (live 2026-11-03, match A2C3: lying on the ground, no
// control, full health on the server). The client keeps a death of its own on that body, so a revive is the respawn in place: a new
// body at the place, the old one gone from both clients, the player's own entity moved to it, the states of the old life not on
// the new body on the player's client, and the player walks.
func TestARetributionRevivedPlayerStandsAndWalksOnANewBody(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	mine, theirs := viewOf(t, a, p), viewOf(t, a, q)
	a.runToPlay()
	liveAcked(a, 4, p, q)
	f := p.feet()
	q.mover.Position = [3]float64{f[0] + 20, f[1], f[2]}
	liveAcked(a, 1, p, q)
	a.m.combat.Kill(p, nil)
	liveAcked(a, 3, p, q)
	if !a.m.combat.IsDead(p) {
		t.Fatal("the player is not down")
	}
	if !mine.State(p.body, downedGraph, deadStateOf(t, a)) {
		t.Fatal("the bench's client does not have the down's countdown on")
	}
	downed, lay := p.body, p.feet()
	q.mover.Position = [3]float64{f[0] + 1, f[1], f[2]}
	for i := 0; i < 400 && p.body == downed; i++ {
		liveAcked(a, 0.025, p, q)
	}
	if p.body == downed {
		t.Fatalf("the revive did not give a new body: dead %v, revive %v of %v", a.m.combat.IsDead(p), p.bodyScript.Comp.EntityVar(reviveProgress, false), p.bodyScript.Comp.EntityVar(reviveNeeded, false))
	}
	if a.m.combat.IsDead(p) {
		t.Fatal("the new body is dead")
	}
	if v := p.bodyScript.Comp.EntityVar(0x1DE, false); v != nil && v.Value() == true {
		t.Error("the new body's dead flag #478 is on")
	}
	if at := p.feet(); math.Hypot(at[0]-lay[0], at[2]-lay[2]) > 0.01 {
		t.Errorf("the revived body stands at %v, it lay at %v", at, lay)
	}
	liveAcked(a, 0.5, p, q)
	for name, view := range map[string]interface{ Exists(uint32) bool }{"its own": mine, "the teammate's": theirs} {
		if view.Exists(downed) {
			t.Errorf("%s client still has the body that died", name)
		}
		if !view.Exists(p.body) {
			t.Errorf("%s client does not have the new body", name)
		}
	}
	if mine.Instance(p.body, downedGraph) == 0 {
		t.Fatal("the player's client has no 0x125E on the new body")
	}
	if mine.State(p.body, downedGraph, deadStateOf(t, a)) {
		t.Error("the client's copy of the new body has the down's state on")
	}
	moved := false
	for _, u := range a.boxes[p].entities {
		moved = moved || u.Entity == p.entity && u.Op == world.OpUpdate
	}
	if !moved {
		t.Error("the player's entity was not moved to the new body")
	}
	// the revive's 0x0EC6 (played on the body by 0x0F45/0x0D29/0x194F) holds the new body still for its first 1.5 s
	// (MovementMod 0), then lets it walk
	walk := func() float64 {
		before, frame := p.feet(), commandsOf(p)
		for range 30 {
			frame++
			p.TakeCommands([]commands.Command{{Frame: frame, Forward: 127, Subframe: commands.NoSubframe}})
			a.run(0.016)
		}
		at := p.feet()
		return math.Hypot(at[0]-before[0], at[2]-before[2])
	}
	if d := walk(); d > 0.1 {
		t.Errorf("the revived body walks %.2f m inside the revive's 1.5 s hold", d)
	}
	d := 0.0
	for k := 0; k < 6 && d < 0.5; k++ {
		d = walk()
	}
	if d < 0.5 {
		t.Errorf("the revived body does not walk 3 s after the revive: %.2f m", d)
	}
	// the down's countdown is over with the down: past its 45 s the mission goes on with nobody down (live: 3626 and A2C3 lost)
	a.live(downedSeconds+10, p, q)
	if a.m.over() {
		t.Error("the mission ended after the revive with nobody down")
	}
}

// liveAcked is bench.live with each client acknowledging the statescript chunks it was sent, so that they go on.
func liveAcked(a *bench, seconds float64, players ...*Player) {
	for end := a.now + seconds; a.now < end; {
		a.live(0.016, players...)
		for _, p := range players {
			for _, u := range a.boxes[p].entities[a.boxes[p].acked:] {
				if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
					s.Arrived(u.ChunkLast)
				}
			}
			a.boxes[p].acked = len(a.boxes[p].entities)
		}
	}
}

// deadStateOf is the state of 0x125E that a down holds on: the countdown 0x125E n18.
func deadStateOf(t *testing.T, a *bench) int {
	t.Helper()
	g := a.m.deps.Graphs.Graph(downedGraph)
	if g == nil || g.Nodes[18].Class != "STUStatescriptStateChaseVar" {
		t.Fatal("0x125E n18 is not the countdown")
	}
	return g.Nodes[18].State
}

// Catches (live 2026-11-03: every special's "health bar shows fully blue"; "my bullets don't register"): a mission unit's client with no
// pools. A unit's pools are its 0x0E62's and 0x143A's HealthPool states (DATA, 0x0E62 and 0x143A at Normal): a made unit's server
// pools are the data's, shots take the shields and then the health, and after a hit the client's copy reads as the server does.
// The made body's create carries its pools too (entities.Entity.Create, poolsComponent), so its client has the bar before a hit.
func TestARetributionUnitsBarsHoldTheDatasPools(t *testing.T) {
	for _, c := range []struct {
		name            string
		kind            uint64
		health, shields float64
	}{
		{"Enforcer", guidname.HeroEnforcer, 250, 100}, {"Trooper", guidname.HeroTrooper, 200, 0}, {"Sniper", guidname.HeroSniper, 300, 0},
		{"Assassin", guidname.HeroAssassin, 400, 100}, {"Heavy Assault", guidname.HeroHeavyAssault, 6000, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
			a.runToPlay()
			a.live(1, p)
			f := p.feet()
			u := a.stormMake(c.kind, [3]float64{f[0] + 6, f[1], f[2]}, f)
			if u == nil {
				t.Fatalf("no unit of %X", c.kind)
			}
			frame := commandsOf(p)
			shoot := func(fire bool) {
				at := a.unitFeet(u)
				at[1] += 1
				yaw, pitch := symAimAt(a, p, at)
				frame++
				keep := p.mover.Position
				buttons := 0
				if fire {
					buttons = btnPrimary
				}
				p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Yaw: yaw, Pitch: pitch, Subframe: commands.NoSubframe}})
				p.mover.Position, p.mover.Velocity = keep, [3]float64{}
				a.run(0.016)
				a.m.RemoteMovements(p)
			}
			for range 30 {
				shoot(false)
			}
			v := a.m.combat.VitalsAt(u.ID)
			if v.Most[world.HealthPool] != c.health || v.Most[world.ShieldsPool] != c.shields {
				t.Fatalf("the server's pools are %v", v.Most)
			}
			for i := 0; i < 900 && v.Total() == c.health+c.shields; i++ {
				shoot(true)
			}
			if v.Total() == c.health+c.shields {
				t.Fatal("900 frames of fire did not hurt the unit")
			}
			if c.shields > 0 && v.Now[world.ShieldsPool] > 0 && v.Now[world.HealthPool] != c.health {
				t.Errorf("a hit took health (%v) with shields left (%v)", v.Now[world.HealthPool], v.Now[world.ShieldsPool])
			}
		})
	}
}

// Catches (live 2026-11-03: "many desyncs running into objects and bots"): another player's body, a mission's unit above all (units are
// players), an obstacle where the server has it now, the view delay ahead of where the client stops against it. A body is where the
// client's ring of its records has it for the command stepped; across a teleport the ring takes the earlier record whole, not a
// place between; and a body killed beside the player stays solid until the record that says it is dead is on its way. The
// body here is a teammate's, whose place the test sets each tick (a unit's AI moves its own).
func TestARetributionBodiesStopThePlayerWhereItsClientPosesThem(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(1, p, q)
	x, y, z := q.feet()[0], q.feet()[1], q.feet()[2]
	obstacleX := func(frames int) (float64, bool) {
		for _, o := range a.m.obstaclesFor(p, commands.Command{Frame: uint32(a.m.tick - frames), Subframe: commands.NoSubframe}) {
			if o.Friendly {
				return float64(o.A[0]), true
			}
		}
		return 0, false
	}
	tick := func() {
		a.step()
		q.mover.Position, q.mover.Velocity = [3]float64{x, y, z}, [3]float64{}
		q.shownRing = nil // the test moves the body with no command, so its record is built as it stands (shownAt)
		a.m.RemoteMovements(p)
	}
	placed := map[int]float64{} // the record of each tick, on the client's grid
	for range 20 {
		x += 0.1
		tick()
		placed[a.m.tick] = onRecordGrid(q.feet())[0]
	}
	if got, ok := obstacleX(5); !ok || math.Abs(got-placed[a.m.tick-5]) > 0.01 || math.Abs(got-x) < 0.2 {
		t.Errorf("five ticks of view back the body is an obstacle at x %v, its client draws it at %v (the server has it at %v)", got, placed[a.m.tick-5], x)
	}
	if got, ok := obstacleX(1); !ok || math.Abs(got-placed[a.m.tick-1]) > 0.01 {
		t.Errorf("a tick of view back the body is an obstacle at x %v, its client draws it at %v", got, placed[a.m.tick-1])
	}
	// its record shows the step a blocked body made, not the speed it was pushed at (mover.ShownVelocity)
	frame := commandsOf(q)
	for range 2 {
		frame++
		q.TakeCommands([]commands.Command{{Frame: frame, Subframe: commands.NoSubframe}})
	}
	q.mover.Velocity = [3]float64{100, 0, 0}
	if got := q.movement().Velocity; got[0] == 100 {
		t.Errorf("a body pushed at 100 m/s that went a step is shown %v", got)
	}
	q.mover.Velocity = [3]float64{}
	x, y, z = q.feet()[0], q.feet()[1], q.feet()[2]
	// a teleport: the ring's two records have other break counters, so the earlier one stands whole until its time is over
	tick()
	tick()
	from, before := onRecordGrid(q.feet())[0], a.m.tick
	q.mover.Relocate([3]float64{x + 10, y, z})
	q.mover.Discontinue()
	x += 10
	tick()
	tick()
	between := commands.Command{Frame: uint32(before + 1), Extra: q.quanta / 2000, Subframe: commands.NoSubframe} // half a tick after before
	found := false
	for _, o := range a.m.obstaclesFor(p, between) {
		if o.Friendly {
			found = true
			if math.Abs(float64(o.A[0])-from) > 0.01 {
				t.Errorf("between the two sides of a teleport of 10 m the body is an obstacle at x %v, want the place before it (%v)", o.A[0], from)
			}
		}
	}
	if !found {
		t.Error("no obstacle at the teleport")
	}
	// dead: solid until a record says so
	tick()
	tick()
	a.m.combat.Kill(q, nil)
	if _, ok := obstacleX(0); !ok {
		t.Error("the killed body went from the world before its client got the record that says it is dead")
	}
	tick()
	tick()
	if _, ok := obstacleX(0); ok {
		t.Error("the killed body still stops the player after the record that says it is dead")
	}
}
