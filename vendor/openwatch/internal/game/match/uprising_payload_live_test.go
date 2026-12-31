// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Two clients read the payload's component 51 during repeated Slicer burns and Detonator blasts. Start the units on
// approaches the deployed cart's lane supports and let their own graphs move and attack.
func TestUprisingPayloadDamageAcrossApproaches(t *testing.T) {
	a := newUprisingBench(t, true)
	players := []*Player{a.join(1, "A", 0), a.join(2, "B", 0)}
	first, second := viewOf(t, a, players[0]), viewOf(t, a, players[1])
	left := newClientCopies(t, a, players[0], nil)
	right := newClientCopies(t, a, players[1], nil)
	a.onTick = func() { left.apply(); right.apply() }
	for _, p := range players {
		a.spawn(p)
	}
	a.uprisingToPlay(players)
	a.m.mode.Comp.SendMessage(uprisingNextObjective, nil, 0)
	if !a.uprisingDrive(players, 90, func() bool { return a.uprisingStep() == uprisingCharge }) {
		t.Fatal("the cart was not deployed")
	}
	payload := a.uprisingPayload()
	if payload == nil {
		t.Fatal("no cart")
	}
	subject, ok := payload.CombatSubject()
	if !ok {
		t.Fatal("the cart has no health")
	}
	for _, p := range players {
		a.m.combat.SetInvincible(p.body, nil, true)
	}
	const slicer, detonator = 0x0400000000001842, 0x040000000000187E
	for _, row := range []struct {
		unit uint64
		x, z float64
		min  float64
	}{
		{slicer, -8, 0, 50}, {slicer, 8, 0, 50},
		{detonator, -8, 0, 1000}, {detonator, 8, 0, 1000}, {detonator, 0, 8, 1000},
	} {
		at, _, _ := payload.Pose()
		spawn, ok := a.m.groundUnder([3]float64{at[0] + row.x, at[1], at[2] + row.z})
		if !ok {
			t.Fatalf("no ground at cart offset (%v, %v)", row.x, row.z)
		}
		id, made := a.m.madeSet().MakeEntity(nodes.Making{Definition: row.unit, Maker: GameModeEntity, HasTeam: true, Team: 1,
			Position: expr.Vec3{X: spawn[0], Y: spawn[1], Z: spawn[2]}})
		if !made {
			t.Fatalf("could not spawn %X", row.unit)
		}
		pawn := a.m.made.Get(id)
		before := subject.Vitals.Total()
		for end := a.now + 12; a.now < end; {
			for e := range a.m.madeSet().Each() {
				if e.ID != id && e.Body && !e.Died() && a.m.madeTeam(e) == 1 {
					a.takeUnit(e)
				}
			}
			a.step()
			if subject.Vitals.DamageFrom(id, a.m.now) >= row.min && (row.unit == slicer || pawn.Died()) {
				break
			}
		}
		after := subject.Vitals.Total()
		damage := subject.Vitals.DamageFrom(id, a.m.now)
		if damage < row.min || before-after < row.min {
			t.Errorf("unit %X from %v to %v: damage %.3f, cart %.3f to %.3f, want at least %.0f damage",
				row.unit, spawn, pawn.Position, damage, before, after, row.min)
		}
		for i, client := range []*clientview.Client{first, second} {
			now, most, known := client.Health(payload.Entity())
			if !known || most != 10000 || math.Abs(now-after) > 0.001 {
				t.Errorf("client %d sees %v/%v health (known %t), server has %v/10000", i, now, most, known, after)
			}
		}
		if !pawn.Died() {
			a.takeUnit(pawn)
		}
	}
}
