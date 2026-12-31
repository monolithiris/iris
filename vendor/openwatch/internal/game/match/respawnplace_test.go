// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// standsAt is how far the body's feet are from a place on the ground plane.
func standsAt(p *Player, at [3]float64) float64 {
	return math.Hypot(p.mover.Position[0]-at[0], p.mover.Position[2]-at[2])
}

// controlBodies is a Control match on Ilios with one player a team, each picked the hero and played until the controller's graph
// made both bodies.
func controlBodies(t *testing.T, hero uint64) (*bench, *Player, *Player) {
	t.Helper()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	a := newBenchWith(t, game, nil)
	p, q := a.join(1, "blue", 0), a.join(2, "red", 1)
	a.spawn(p)
	a.spawn(q)
	a.pick(p, hero)
	a.pick(q, hero)
	for i := 0; i < 60*62 && !(p.hasBody && q.hasBody && p.hero.GUID == hero); i++ {
		a.step()
	}
	if !p.hasBody || !q.hasBody || p.controller == nil {
		t.Fatalf("no bodies from the controllers' graphs after a minute (%v %v)", p.hasBody, q.hasBody)
	}
	return a, p, q
}

// A Respawn with m_isResurrection (in place, a resurrection) brings the dead pawn back where it lies and facing as it faced, whatever
// place the order names besides, the same body (reviveInPlace). After commit 5a7f3bfb
// (respawnplace_test.go TestARespawnInPlaceKeepsTheBodysPlace).
func TestARespawnInPlaceKeepsTheBodysPlace(t *testing.T) {
	t.Parallel()
	a, p, q := controlBodies(t, strikeHero)
	a.run(1)
	if !a.m.combat.Kill(p, q) {
		t.Fatal("the kill did not kill")
	}
	lay, yaw, old := p.mover.Position, p.mover.Yaw, p.body
	a.m.controllerRespawn(p, nodes.RespawnRequest{
		Controller: p.entity, Targets: []uint32{p.body}, InPlace: true,
		Position: expr.Vec3{X: lay[0] + 20, Y: lay[1], Z: lay[2] + 20}, HasPosition: true, Yaw: 90, HasYaw: true,
	})
	if a.m.combat.IsDead(p) || p.body != old {
		t.Fatalf("the in-place respawn left the pawn dead (%v) or made a new body (%08X, was %08X)", a.m.combat.IsDead(p), p.body, old)
	}
	if flat := standsAt(p, lay); flat > 1e-3 || math.Abs(p.mover.Position[1]-lay[1]) > 1e-3 || abs(p.mover.Yaw-yaw) > 1 {
		t.Errorf("the in-place respawn stands at %v facing %d, want where the body lay: %v facing %d", p.mover.Position,
			p.mover.Yaw, lay, yaw)
	}
	a.run(0.1)
}

// An order that names an entity that is no spawn point puts the body where that entity stands (a player's body), and one that
// names nothing the match places falls back to the player's own spawn place. After commit 5a7f3bfb
// (spawnpoints.go placeSpawn, positionOf).
func TestAnOrderNamingAnEntityPutsTheBodyWhereItStands(t *testing.T) {
	t.Parallel()
	a, p, q := controlBodies(t, strikeHero)
	at := a.m.spawnPlaceOf(p, q.body, expr.Vec3{}, false, 0, false)
	if at.position != q.mover.Position {
		t.Errorf("an order naming the other player's body puts the body at %v, want where that body stands, %v", at.position, q.mover.Position)
	}
	if at := a.m.spawnPlaceOf(p, 0x7FFFFFF1, expr.Vec3{}, false, 0, false); at.position != p.spawn.position {
		t.Errorf("an order naming no entity the match places puts the body at %v, want the player's spawn place %v", at.position, p.spawn.position)
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// A hero changed in the spawn room on a living pawn is made where the pawn stood, not at the room's point the mode's answer
// names, and once: the next body is not made a second time at the point. After commit 5a7f3bfb
// (respawnplace_test.go TestAHeroChangeInTheRoomDoesNotMoveTheNextRespawn, its first half).
func TestAHeroChangeInTheRoomKeepsThePawnsPlace(t *testing.T) {
	t.Parallel()
	a, p, _ := controlBodies(t, strikeHero)
	a.run(1)
	spot := p.mover.Position
	spot[0] += 0.5
	p.mover.Relocate(spot)
	a.run(0.2)
	spot = p.mover.Position
	if !a.m.inSpawnRoom(p) {
		t.Fatalf("at %v the player is not in its spawn room", spot)
	}
	made := 0
	body := p.body
	a.onTick = func() {
		if p.body != body {
			made++
			body = p.body
		}
	}
	a.pick(p, tankHero)
	a.run(1)
	if p.hero.GUID != tankHero {
		t.Fatalf("the pick in the room made %X, want %X", p.hero.GUID, uint64(tankHero))
	}
	if flat := standsAt(p, spot); flat > 0.05 {
		t.Errorf("the new hero stands at %v, %.3f m from the spot it was picked at %v", p.mover.Position, flat, spot)
	}
	if made != 1 {
		t.Errorf("the pick made %d bodies, want 1", made)
	}
}

// A resurrection keeps the cooldown an ability had left (m_cooldownZeroedOnRez 0 in every Ability), less what fell while the hero
// lay dead; a respawn by the timer begins it at 0 (m_cooldownZeroedOnNonRezRespawn 1 in Recall). Before keptCooldowns a
// resurrected hero had every ability ready, as a new body has.
func TestAResurrectionKeepsTheCooldownLeftARespawnDoesNot(t *testing.T) {
	t.Parallel()
	s, p, foe := pair(t, heroGUID(t, testDeps(t), "Tracer"), [3]float64{0, 0, 30})
	idle := func(seconds float64) { s.drive(seconds, actor{p, steady(input{})}, actor{foe, steady(input{})}) }
	idle(0.5)
	s.drive(0.05, actor{p, steady(input{held: true, buttons: btnAbility2})}, actor{foe, steady(input{})})
	idle(2)
	before := keptCooldowns(p, true)
	if len(before) == 0 {
		t.Fatal("Recall left no cooldown running: the case is not the one this test is for")
	}
	if !s.a.m.combat.Kill(p, foe) {
		t.Fatal("the kill did not kill")
	}
	idle(1)
	old := p.body
	s.a.m.controllerRespawn(p, nodes.RespawnRequest{Controller: p.entity, Targets: []uint32{p.body}, InPlace: true})
	idle(0.1)
	if p.body != old || s.a.m.combat.IsDead(p) {
		t.Fatalf("the resurrection did not bring the same body back to life (%08X, was %08X, dead %v)", p.body, old, s.a.m.combat.IsDead(p))
	}
	after := keptCooldowns(p, true)
	if len(after) != len(before) || after[0].graph != before[0].graph || after[0].node != before[0].node ||
		after[0].left <= 0 || after[0].left >= before[0].left {
		t.Fatalf("after the resurrection the cooldowns are %+v, want those of %+v less the second dead", after, before)
	}
	idle(reviveInvincibleFor) // past the revive's invincible moment (holdRevived)
	if !s.a.m.combat.Kill(p, foe) {
		t.Fatal("the second kill did not kill")
	}
	arena{s.a.m}.SwitchHero(p) // the respawn timer's
	idle(0.1)
	if left := keptCooldowns(p, false); len(left) != 0 {
		t.Errorf("after a respawn by the timer the cooldowns are %+v, want none left", left)
	}
}
