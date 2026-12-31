// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
)

// The burst block of Hanzo's arrow (0x00B9 n5, m_projectileSubVolley) belongs to Storm Arrows: #18944 ("UseVolleyArrow") is copied from
// #10473 ("Ability2Active"), held by the Stack 0x146A n9 while the ability runs. The arrow itself turns its stick flags off and
// its bounce flags on with it, so it ends on its first wall hit (no bounce count, Bounce.Max 0) and the block's one projectile
// leaves along the velocity the bounce left.

// stormWall is a wall across the z axis at z, both windings.
func stormWall(z float64) []collision.Triangle9 {
	const lo, hi = -400.0, 400.0
	a, b, c, d := [3]float64{lo, -50, z}, [3]float64{hi, -50, z}, [3]float64{hi, 100, z}, [3]float64{lo, 100, z}
	tri := func(p, q, r [3]float64) collision.Triangle9 {
		return collision.Triangle9{p[0], p[1], p[2], q[0], q[1], q[2], r[0], r[1], r[2]}
	}
	return []collision.Triangle9{tri(a, b, c), tri(a, c, d), tri(c, b, a), tri(d, c, a)}
}

// stormShot is what one shot's projectiles did, tick by tick.
type stormShot struct {
	arrow, fragment combat.Rocket // the arrow as last seen in flight, the fragment as first seen
	fragments       int
	arrowStuck      bool
	aim             float64 // #677 at the shot, from the arrow's speed (25 + 85 * #18954, n5)
	lost            float64 // the foe's health lost
}

// hanzoShot has Hanzo fire one arrow along +z, an ordinary fully drawn one or (storm) one of Storm Arrows. With foeOnArrow a foe
// stands on the arrow's path 6 m out; else there is a wall 12 m ahead and, as a fragment is born, a foe stands on its path.
func hanzoShot(t *testing.T, storm, foeOnArrow bool) stormShot {
	t.Helper()
	var out stormShot
	sizes := [2]int{1, 1}
	hero, soldier := heroGUID(t, testDeps(t), "Hanzo"), heroGUID(t, testDeps(t), "Soldier: 76")
	s := newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = solidLibrary(t, practice(sizes), stormWall(12))
	}, sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", soldier, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(foe, a, [3]float64{40, 0, 0})
	idle := actor{foe, steady(input{})}
	home, _ := a.steered()
	s.placeFrom(a, a, [3]float64{-home.Position[0], 0, -home.Position[2]}) // the wall is at z 12 from here
	s.drive(0.3, actor{a, steady(input{})}, idle)
	if storm {
		s.drive(0.5, actor{a, steady(input{buttons: btnAbility2})}, idle)  // the cast
		s.drive(0.016, actor{a, steady(input{buttons: btnPrimary})}, idle) // a press looses it (n115)
	} else {
		s.drive(0.9, actor{a, steady(input{buttons: btnPrimary, held: true})}, idle) // n4 draws while held,
		s.drive(0.016, actor{a, steady(input{})}, idle)                              // and looses on the release
	}
	health := healthOf(s, foe)
	onPath := func(r *combat.Rocket, seconds float64) {
		g := 0.5 * 9.8 * seconds * seconds
		mover, _ := a.steered()
		s.placeFrom(foe, a, [3]float64{
			r.Position[0] + r.Velocity[0]*seconds - mover.Position[0],
			r.Position[1] + r.Velocity[1]*seconds - g - 0.9 - mover.Position[1], // the chest on the path
			r.Position[2] + r.Velocity[2]*seconds - mover.Position[2],
		})
	}
	var arrow *combat.Rocket
	known := map[*combat.Rocket]bool{}
	for i := 0; i < 90; i++ {
		for _, r := range s.a.m.combat.Rockets() {
			switch {
			case arrow == nil && r.Definition != 0:
				arrow = r
				known[r] = true
				out.aim = (r.Speed - 25) / 85
				out.arrow = *r
				if foeOnArrow {
					onPath(r, 6/r.Speed)
				}
			case r == arrow:
				if r.Stuck {
					out.arrowStuck = true
				} else {
					out.arrow = *r
				}
			case !known[r] && arrow != nil:
				known[r] = true
				out.fragments++
				if out.fragments == 1 {
					out.fragment = *r
					onPath(r, 0.15)
				}
			}
		}
		s.drive(0.016, actor{a, steady(input{})}, idle)
	}
	if arrow == nil {
		t.Fatalf("no arrow (storm %v)", storm)
	}
	out.lost = health - healthOf(s, foe)
	return out
}

// Catches: the burst firing on a plain arrow (#10473 unset): it must stick in the wall with no projectile after it.
func TestAPlainArrowSticksInAWallAndBreedsNothing(t *testing.T) {
	t.Parallel()
	got := hanzoShot(t, false, false)
	if got.fragments != 0 {
		t.Fatalf("a plain arrow made %d more projectiles at the wall: %+v", got.fragments, got.fragment)
	}
	if !got.arrowStuck {
		t.Fatalf("a plain arrow did not stick in the wall (n5: stick flags (#18944 ? 0 : 1)): %+v", got.arrow)
	}
	if got.lost != 0 {
		t.Fatalf("a foe away from the plain arrow lost %.1f", got.lost)
	}
}

// Catches: a plain arrow not doing its data's damage: n24 #476 = #1588 + (#1589 - #1588) * #677, with 25 and 125 (n25, n26).
func TestAPlainArrowDoesItsDatasDamage(t *testing.T) {
	t.Parallel()
	got := hanzoShot(t, false, true)
	want := 25 + 100*got.aim
	if got.fragments != 0 || math.Abs(got.lost-want) > 1 {
		t.Fatalf("a plain arrow (draw %.3f) took %.1f, want %.1f; %d more projectiles", got.aim, got.lost, want, got.fragments)
	}
}

// Catches: Storm Arrow's block not flying (the client flies it: after the bounce; the arrow's entity 0x144 has
// its gate's STUWeaponComponent), or flying along another line, or with other damage. The data: one projectile
// (m_numProjectilesPerShot 1), along the velocity the bounce left (v' = vt - 0.9 vn, its weight forward [1, 1]), at the volley's
// speed, for #476 with n124's #1589 = 70.
func TestAStormArrowEndsOnAWallAndItsOneFragmentLeavesOnTheBounce(t *testing.T) {
	t.Parallel()
	got := hanzoShot(t, true, false)
	if got.fragments != 1 {
		t.Fatalf("Storm Arrow made %d fragments at the wall, want 1 (arrow %+v)", got.fragments, got.arrow)
	}
	if got.arrowStuck {
		t.Fatal("Storm Arrow stuck in the wall: n5's stick flags are off while #18944 is set")
	}
	f, v := got.fragment, got.arrow.Velocity
	if math.Abs(f.Start[2]-12) > 0.05 || math.Abs(f.Start[0]-got.arrow.Position[0]) > 0.05 || math.Abs(f.Start[1]-got.arrow.Position[1]) > 0.1 {
		t.Fatalf("the fragment starts at %v, the arrow was last at %v before the wall at z 12", f.Start, got.arrow.Position)
	}
	bounced := [3]float64{v[0], v[1], -0.9 * v[2]}
	speed := math.Sqrt(bounced[0]*bounced[0] + bounced[1]*bounced[1] + bounced[2]*bounced[2])
	for i := range bounced {
		if math.Abs(f.Direction[i]-bounced[i]/speed) > 0.02 {
			t.Fatalf("the fragment leaves along %v, the bounce of %v is %v", f.Direction, v, bounced)
		}
	}
	if want := got.arrow.Speed; math.Abs(f.Speed-want) > 0.01 {
		t.Fatalf("the fragment flies at %.2f, the volley's speed is %.2f", f.Speed, want)
	}
	if f.Burst != nil {
		t.Fatal("the fragment has a burst of its own: its volley has none")
	}
	want := 25 + 45*got.aim
	t.Logf("draw %.3f, fragment %v at %v, foe lost %.1f (want %.1f)", got.aim, f.Direction, f.Position, got.lost, want)
	if math.Abs(got.lost-want) > 1 {
		t.Fatalf("a foe on the fragment's path lost %.1f, want %.1f (#476 at draw %.3f)", got.lost, want, got.aim)
	}
}

// Catches: a Storm Arrow on a body bursting (block's m_volleyOnObjectContact is 0), or not doing its data's damage.
func TestAStormArrowOnABodyDoesItsDataAndBreedsNothing(t *testing.T) {
	t.Parallel()
	got := hanzoShot(t, true, true)
	want := 25 + 45*got.aim
	if got.fragments != 0 || math.Abs(got.lost-want) > 1 {
		t.Fatalf("Storm Arrow (draw %.3f) took %.1f, want %.1f; %d more projectiles", got.aim, got.lost, want, got.fragments)
	}
}
