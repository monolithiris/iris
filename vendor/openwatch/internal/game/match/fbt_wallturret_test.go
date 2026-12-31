// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
)

// Live 1103 (Boi): Symmetra's Sentry Turrets placed on walls never beamed an enemy (on the floor they do,
// TestSymmetrasSentryTurretDamagesAnEnemyInRange). A stuck turret stands with its up axis along the surface's normal
// (entities.Entity.HasUp); the server posed its hard points turned by the yaw alone, so on a wall the barrel 0x06 the beam's
// TrackRay (0x1590 n9) starts from stood inside the wall, and the controller's sight ray (entities sightFrom) started 1 m up the
// world's +Y, inside a ceiling. Symmetra throws the turret at a wall 4 m ahead (case wall) or at a ceiling 3.5 m over her
// (case ceiling); the enemy stands 3 m to her side. The turret must stick there and hurt him as a floor turret does (40 a second
// once deployed, ~1.6 s after the shift). Fails without searchWorld.surfaceTurn (wall) and sightFrom (ceiling).
func TestSymmetrasSentryTurretOnAWallDamagesAnEnemy(t *testing.T) {
	t.Parallel()
	var symmetra uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Symmetra" {
			symmetra = h.GUID
		}
	}
	const lo, hi = -400.0, 400.0
	for _, c := range []struct {
		name    string
		surface []collision.Triangle9
		pitch   int
		on      func(at [3]float64) bool
	}{
		{"wall", []collision.Triangle9{ // z = 100, facing -z
			{lo, 1, 100, lo, 30, 100, hi, 30, 100},
			{lo, 1, 100, hi, 30, 100, hi, 1, 100},
		}, 0, func(at [3]float64) bool { return at[2] > 99.4 && at[2] < 100.05 }},
		{"ceiling", []collision.Triangle9{ // y = 4.5 over z 90..102, facing -y
			{lo, 4.5, 90, hi, 4.5, 90, hi, 4.5, 102},
			{lo, 4.5, 90, hi, 4.5, 102, lo, 4.5, 102},
		}, -15000, func(at [3]float64) bool { return at[1] > 3.9 && at[1] < 4.55 }},
	} {
		s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = solidLibrary(t, practice([2]int{1, 1}), c.surface) },
			sceneHero{"Alpha", symmetra, 0}, sceneHero{"Bravo", tankHero, 1})
		a, foe := s.order[0], s.order[1]
		here := a.mover.Position
		s.placeFrom(a, a, [3]float64{0, 1 - here[1], 96 - here[2]})
		s.placeFrom(foe, a, [3]float64{3, 0, 1})
		look := input{pitch: c.pitch, held: true}
		s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
		before := healthOf(s, foe)
		press := look
		press.buttons = btnShift
		s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
		s.drive(3.45, actor{a, steady(look)}, actor{foe, steady(input{})})
		turret := turretOf(s)
		if turret == nil {
			t.Errorf("%s: no turret 3.5 s after Symmetra's shift", c.name)
			continue
		}
		at := [3]float64{turret.Position.X, turret.Position.Y, turret.Position.Z}
		hp, _ := searchWorld{s.a.m}.HardPoint(turret.ID, guidname.HardPointBarrel)
		target, _, _, _ := s.a.m.made.ShooterAim(turret.ID)
		t.Logf("%s: turret at %.3v rotation %v, barrel 0x06 at %.3v, engaged %v (enemy %v)", c.name, at, turret.Rotation(), hp,
			target, foe.Body())
		if !c.on(at) || math.IsNaN(at[0]) {
			t.Errorf("%s: the turret stands at %.3v, not on the %s", c.name, at, c.name)
			continue
		}
		// 40 a second from deploy, less the turn before its aim comes within the fire tolerance (entities aimedWithin: the wall
		// turret deploys about 123 degrees off the enemy and turns at 0x0191 n4's 6 rad/s, about 0.36 s to within 10 degrees)
		if lost := before - healthOf(s, foe); lost < 40*1.25 {
			t.Errorf("%s: the enemy 3 m away lost %g health in 3.45 s to the turret, want 40 a second from deploy once aimed (about 60)", c.name, lost)
		}
	}
}
