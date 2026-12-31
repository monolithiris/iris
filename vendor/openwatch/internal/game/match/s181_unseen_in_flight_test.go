// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/world"
)

// TestBioticGrenadeIsShownWhereItLandsNotAtTheThrow (s181): the only volley whose server entity s161b's rule
// (combat.unseenInFlight) keeps from the clients in flight is Baptiste's Biotic Launcher grenade 0x29AD (1932 n58, graph 1C26).
// Data census over every m_projectileEntity: the no-mover definitions with graphs are 0x020D, 0x2CBA, 0x034F, 0x1E60, 0x1E61
// and Sigma's 0x18B7, which a record names or which are the drawn shot (carriedToItsStick, drawnByItsEntity), and 0x0045 and
// 0x29AD, which go through fx3. Its flight is the shot record's copy on every client; its entity, with no movement component, could
// only stand at the throw. Its graph's ways in are flight_ended (1C26 n0: Wait, TrackTargets/ModifyHealth, destroy) and n11 /
// n13, none of which plays in flight, so nothing is lost there. Catches: the grenade shown during its flight (it stood at his hand),
// or shown at the throw's place after its end.
func TestBioticGrenadeIsShownWhereItLandsNotAtTheThrow(t *testing.T) {
	t.Parallel()
	x := s73New(t, "Baptiste", false)
	start := x.me.mover.Position
	var grenade uint32
	shown := false
	for i := 0; i < 125 && !shown; i++ { // 2 s
		in := input{pitch: 2000}
		if i < 3 {
			in.buttons = btnSecondary
		}
		x.play(0.016, in)
		for _, e := range x.madeAll() {
			if e.Definition&0xFFFF == 0x29AD {
				grenade = e.ID
			}
		}
		if grenade == 0 {
			continue
		}
		for vi, v := range x.views {
			if !v.Exists(grenade) {
				continue
			}
			shown = true
			where := v.Entity(grenade).Position
			if d := math.Hypot(where[0]-start[0], where[2]-start[2]); d < 2 {
				t.Errorf("client %d has the grenade %08X at %v, %.2f m from the throw, at tick %d", vi, grenade, where, d, i)
			}
		}
	}
	if grenade == 0 {
		t.Fatal("no grenade 0x29AD was made")
	}
	if !shown {
		t.Errorf("no client was shown the grenade %08X at its end", grenade)
	}
}

// TestAccretionGivesEachClientOneCopyToExplode (s181, s161b: does Accretion explode twice on a client?): the rock's shot names its
// entity 0x18B7 (combat.drawnByItsEntity) and makes no copy beside it, so each client flies one rock, the entity, whose explosion
// comes from the finish the shot's end sends it (Projectiles.finishBound). The rock's graph 1EB9 plays no effect of its own: its
// states are Wait, DataFlowMapping, two PhysicsExplosion (n4 at the Start, n10 after flight_ended: the physics world's push of
// loose bodies, nodes.physicsState), ChaseVar, TrackTargets/ModifyHealth, SetVar and two client-only shared-var blocks
// (STUStatescriptStateClientOnlyController, STUStatescriptStateClientOnlySharedVars), and no PlayEffect. So one rock per client is
// one explosion. Catches: a copy beside the named entity (two rocks), or a client whose record does not name the rock (a bare copy:
// Sigma's own drawn at its first-person scale, user 2026-12-07: "sigs rock being too small ... on the players view").
func TestAccretionGivesEachClientOneCopyToExplode(t *testing.T) {
	t.Parallel()
	x := s73New(t, "Sigma", false)
	yaw, pitch := x.aim(x.foe)
	seen := map[*projectiles.Shot]bool{}
	for i := 0; i < 94; i++ { // 1.5 s
		in := input{yaw: yaw, pitch: pitch, held: true}
		if i < 3 {
			in.buttons = btnAbility2
		}
		x.drive(0.016, actor{x.me, steady(in)}, actor{x.ally, steady(input{})}, actor{x.foe, steady(input{yaw: 32768})})
		x.s73Ack()
		for _, sh := range x.a.m.combat.Projectiles().Shots() {
			if sh.Definition&0xFFFF == 0x18B7 && !seen[sh] {
				seen[sh] = true
				if len(sh.SeenIDs) != 0 {
					t.Errorf("the rock's shot makes copies %v beside its entity", sh.SeenIDs)
				}
				owner := false
				for _, b := range sh.BoundIDs {
					owner = owner || int(b[0]) == x.me.slot
				}
				if !owner {
					t.Errorf("the rock's shot does not name its entity to Sigma's client (slot %d): %v", x.me.slot, sh.BoundIDs)
				}
			}
		}
	}
	if len(seen) != 1 {
		t.Errorf("%d shots of the rock 0x18B7, want 1", len(seen))
	}
	var rock uint32
	for sh := range seen {
		for _, b := range sh.BoundIDs {
			rock = b[1]
		}
	}
	finished := false
	for _, u := range x.a.boxes[x.me].entities {
		finished = finished || u.Entity == rock && u.Op != world.OpDestroy && u.Ch2 != nil
	}
	if rock != 0 && !finished {
		t.Errorf("Sigma's client got no finish on the rock %08X: no explosion (Projectiles.finishBound)", rock)
	}
}
