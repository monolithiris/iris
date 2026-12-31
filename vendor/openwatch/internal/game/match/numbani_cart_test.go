// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/gamehost"
)

func TestRankedNumbaniPayloadStopsBetweenObjectives(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapNumbani, guidname.ModeHybrid, "Hybrid", false, []int{3, 3})
	if !ok {
		t.Fatal("Numbani Hybrid unavailable")
	}
	a := newBenchCard(t, game, guidname.CardCompetitiveSeason32, serverOnly(func(d *Deps) {
		d.Settings.Rules = map[int]expr.Value{0x2548: true}
	}))
	var players [2][]*Player
	heroes := []uint64{chargeHero, strikeHero, guidname.HeroTracer}
	for i := 0; i < 6; i++ {
		team := i % 2
		p := a.join(uint64(i+1), string(rune('a'+i)), team)
		p.rank = &gamehost.Rank{Rating: 2500}
		players[team] = append(players[team], p)
		a.spawn(p)
		a.pick(p, heroes[i/2])
	}
	for i := 0; i < 120*62 && modeStage(a) != 3; i++ {
		a.step()
		a.skipIdle(players[0][0], 1, 2)
	}
	if modeStage(a) != 3 {
		t.Fatalf("expected the attack phase, got stage %d", modeStage(a))
	}
	r := a.m.modePlay.mode
	attack := expr.Int(modeVar(r, modeAttacking))
	objective := func() uint32 { return expr.ToEntity(modeVar(r, modePhaseEnd)) }
	first := objective()
	var point, cart *mapobjs.Runner
	for _, o := range a.m.objects.Runners {
		if o.Entity() == first {
			point = o
		}
		for _, g := range o.Graphs {
			if g.Index == 0x1225 && o.Routed() && !o.Gone {
				cart = o
			}
		}
	}
	if point == nil || cart == nil {
		t.Fatal("missing point A or payload")
	}
	if events := cart.Comp.World.(runtime.RouteWorld).RouteEvents(); len(events) == 0 || events[0].Distance != 0 {
		t.Fatalf("expected the authored event at the route start, got %+v", events)
	}
	stand := func(at [3]float64, attackers, defenders int) {
		for team, members := range players {
			on := defenders
			if team == attack {
				on = attackers
			}
			for i, p := range members {
				pos := expr.Vec3{X: at[0] + 0.6*float64(i-1), Y: at[1] + 1, Z: at[2]}
				if i >= on {
					pos.Y += 30
				}
				a.m.teleportOther(p.body, pos)
			}
		}
	}
	if _, err := a.m.SetRemainingTime(players[0][0], 600); err != nil {
		t.Fatal(err)
	}
	pointAt, _, _ := point.Pose()
	for i := 0; i < 90*62 && objective() == first; i++ {
		stand(pointAt, 3, 0)
		a.step()
	}
	if objective() == first || objective() == 0 {
		t.Fatal("point A was not captured")
	}
	phase := objective()
	step := func(attackers, defenders int) {
		at, _, _ := cart.Pose()
		stand(at, attackers, defenders)
		a.step()
	}
	tell := func(when string) {
		counter, _ := cartScalar(cart, cartCounter)
		target, _ := cartScalar(cart, cartDriveTo)
		lock, _ := cartScalar(cart, cartContestL)
		t.Logf("%s: objective %08X, distance %.2f, checkpoint %v, target %v, attackers %d, defenders %d, contest %v",
			when, objective(), cart.Distance(), counter, target, cartList(cart, cartAttackers), cartList(cart, cartDefenders), lock)
	}
	tell("after capture A")
	for i := 0; i < 10*62 && cart.Distance() < 0.1; i++ {
		step(3, 0)
	}
	if cart.Distance() < 0.1 {
		t.Fatal("the cart never left point A")
	}
	for range 62 {
		step(0, 1)
	}
	before := cart.Distance()
	for range 5 * 62 {
		step(0, 1)
	}
	if delta := cart.Distance() - before; delta > 0.02 {
		tell("defender alone between A and B")
		t.Errorf("the payload moved %.2f m forward with only a defender after A", delta)
	}
	for i := 0; i < 25*62 && cart.Distance() > 0; i++ {
		step(0, 0)
	}
	if cart.Distance() != 0 {
		t.Fatalf("the empty payload did not roll back to the start: %.2f m", cart.Distance())
	}
	for range 2 * 62 {
		step(3, 0)
	}
	if counter, _ := cartScalar(cart, cartCounter); expr.Int(counter) != 1 || cart.Distance() <= 0 {
		t.Fatalf("after resuming from the start: checkpoint count %v, distance %.2f m", counter, cart.Distance())
	}
	for i := 0; i < 180*62 && objective() == phase && modeStage(a) == 3; i++ {
		step(3, 0)
	}
	if objective() == phase || modeStage(a) != 3 {
		tell("checkpoint B not passed")
		t.Fatal("did not advance from checkpoint B to the final phase")
	}
	tell("after checkpoint B")
	for range 62 {
		step(1, 1)
	}
	before = cart.Distance()
	for range 3 * 62 {
		step(1, 1)
	}
	if delta := cart.Distance() - before; delta > 0.02 {
		tell("contested after B")
		t.Errorf("the payload moved %.2f m forward while contested after B", delta)
	}
}
