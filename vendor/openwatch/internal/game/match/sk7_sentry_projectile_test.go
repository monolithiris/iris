// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/world"
)

// Catches: Symmetra's Sentry Turret without a model on the floor or a wall (user 2026-11-01). Its definition 0x2658 is a
// projectile (STUProjectileVisualComponent); the volley 0x157E n30 is ShotsOnly (lifetime 0) and not predicted, and its shot
// record named no entity, while the turret was a plain create after its stick: live (sk7 run 20261101-160119) the client held
// the turret (health, graphs, ally marker) but drew no model. Now the shot's record names the server's turret entity, which is
// created at the throw: 0.1 s after the shift, before it lands, her client has the turret's create and the shot names it.
// Fails without combat routing the volley through projectiles.FiredAs.
func TestSymmetrasSentryTurretIsTheShotsProjectile(t *testing.T) {
	t.Parallel()
	var symmetra uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Symmetra" {
			symmetra = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", symmetra, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 5})
	look := input{pitch: 1000, held: true} // a little down: it flies a while before it lands
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	box := a.out.(*reelTap).out.(*testBox)
	queued := len(box.entities)
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	var turret *entities.Entity
	for i := 0; i < 30 && turret == nil; i++ { // the throw leaves after its cast
		s.drive(1.0/60, actor{a, steady(look)}, actor{foe, steady(input{})})
		turret = turretOf(s)
	}
	if turret == nil {
		t.Fatalf("no turret 0.55 s after Symmetra's shift")
	}
	named := false
	for _, shot := range s.a.m.combat.Projectiles().Shots() {
		for _, id := range shot.SeenIDs {
			named = named || (shot.Definition&0xFFFF == 0x2658 && int(id[0]) == a.Slot() && id[1] == turret.ID)
		}
	}
	if !named {
		t.Fatalf("no shot of 0x2658 names the turret %08X for Symmetra's client", turret.ID)
	}
	created := false
	for _, u := range box.entities[queued:] {
		created = created || (u.Entity == turret.ID && u.Op == world.OpCreate)
	}
	if !created {
		t.Fatalf("Symmetra's client was queued no create of the turret %08X as it was made (before it lands)", turret.ID)
	}
}
