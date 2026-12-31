// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/vec"
)

// scrapShot fires one Scrap Gun button at a foe the given metres ahead and is the health it takes, tick by tick.
func scrapShot(t *testing.T, buttons int, ahead float64) []float64 {
	t.Helper()
	hog := heroGUID(t, testDeps(t), "Roadhog")
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", hog, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	// placed before the shooter's first command: the scene's command frames start at the tick of the first drive and do not
	// run on through placeFrom's ticks, so placed after it the shell (flown in the shooter's frames, combat.seenBodies) met
	// the foe where he stood 0.4 s of ticks before he was placed
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, ahead})
	s.drive(0.5, actor{a, steady(input{})})
	last := healthOf(s, foe)
	var drops []float64
	s.a.onTick = func() {
		if f := healthOf(s, foe); f != last {
			drops = append(drops, last-f)
			last = f
		}
	}
	s.drive(0.1, actor{a, steady(input{buttons: buttons})})
	s.drive(0.7, actor{a, steady(input{})})
	s.a.onTick = nil
	return drops
}

// Catches: Scrap Gun's secondary (01C6 n29) whose shell ends at its lifetime (0.15 s at #6368 = 60 m/s: 9 m) with nothing after
// it: the 25 fragments of its burst
// were never flown on the server, so a foe beyond the 9 m took nothing while every client drew them. 14 m ahead, 5 m past the
// burst, the cone (8 degrees, rings 0/.3/.6/1) is at most 0.7 m across: most of the 25 land, at 6.6 (#476, 01C6 n75) each.
func TestScrapGunsFragmentsHurtAFoeBeyondTheBurst(t *testing.T) {
	t.Parallel()
	drops := scrapShot(t, btnSecondary, 14)
	total := 0.0
	for _, d := range drops {
		total += d
	}
	t.Logf("foe 14 m ahead: drops %v, total %.1f", drops, total)
	if total < 10*6.6 {
		t.Fatalf("the foe beyond the burst took %.1f, want at least 10 of the 25 fragments at 6.6", total)
	}
}

// Catches: fragments that leave from the shooter instead of the burst point, along something other than the shell's way, or in
// another count than the data's: all 25 start 9 m along the aim (60 m/s for 0.15 s, the shell's tick lost to its first still tick
// as the client's) and lie within the 8 degrees of #230.
func TestScrapGunsFragmentsLeaveTheBurstPointAlongTheShell(t *testing.T) {
	t.Parallel()
	hog := heroGUID(t, testDeps(t), "Roadhog")
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", hog, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.drive(0.5, actor{a, steady(input{})})
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, -20})
	var fragments []*combat.Rocket
	s.a.onTick = func() {
		for _, r := range s.a.m.combat.Rockets() {
			if r.Count == 25 && !slices.Contains(fragments, r) {
				fragments = append(fragments, r)
			}
		}
	}
	s.drive(0.1, actor{a, steady(input{buttons: btnSecondary})})
	s.drive(0.4, actor{a, steady(input{})})
	s.a.onTick = nil
	if len(fragments) != 25 {
		t.Fatalf("%d fragments, want the data's 25", len(fragments))
	}
	eye := a.mover.Position
	for _, f := range fragments {
		along := math.Hypot(f.Start[0]-eye[0], f.Start[2]-eye[2])
		if along < 8 || along > 9.5 {
			t.Fatalf("a fragment leaves %.2f m from the shooter, want the burst about 9 m on (start %v, shooter %v)", along, f.Start, eye)
		}
		if off := math.Acos(vec.Dot(f.Direction, f.Aim)) * 180 / math.Pi; off > 8.1 {
			t.Fatalf("a fragment leaves %.1f degrees off the shell's way, want within #230's 8", off)
		}
		if f.Speed != 80 || f.Direct == nil || math.Abs(f.Direct.Amount-6.6) > 1e-6 {
			t.Fatalf("a fragment flies at %g for %+v, want 80 m/s and #476's 6.6", f.Speed, f.Direct)
		}
	}
}

// Catches: a shell that bursts on a hit: its block names only the expiry, so one that meets a body 6 m ahead deals its direct 50
// (01C6 n29 m_projectileImpact) and nothing more.
func TestAScrapShellThatHitsABodyDealsItsDirectHitAlone(t *testing.T) {
	t.Parallel()
	drops := scrapShot(t, btnSecondary, 6)
	t.Logf("foe 6 m ahead: drops %v", drops)
	if len(drops) != 1 || (math.Abs(drops[0]-50) > 1e-6 && math.Abs(drops[0]-100) > 1e-6) {
		t.Fatalf("drops %v, want one hit of 50 (100 at the head)", drops)
	}
}

// Catches: projectile pellets that ignore their volley's falloff (m_modifyHealthFalloffMinDist, m_modifyHealthFalloffMaxDist, m_modifyHealthScalarAtFalloffMaxDist: 15 to 30 m, down to 0.3): a
// hitscan ray scaled by it, a rocket never did. The distance is the pellet's own flight, so a fragment's starts at the burst.
// HYPOTHESIS (gap): the client has no reader of these fields (OPEN.md line 2407), so that a fragment's distance is not the
// shooter's is a reading of the data, not of code.
func TestScrapGunPelletsFallOffOverTheirOwnFlight(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		buttons int
		ahead   float64
		scale   float64
	}{
		{"primary 22 m: 22 m of flight", btnPrimary, 22, 1 - 0.7*7.0/15},
		{"fragments 29 m: 20 m of flight", btnSecondary, 29, 1 - 0.7*5.0/15},
	} {
		drops := scrapShot(t, tc.buttons, tc.ahead)
		t.Logf("%s: drops %v", tc.name, drops)
		if len(drops) == 0 {
			t.Errorf("%s: no pellet landed", tc.name)
			continue
		}
		for _, d := range drops {
			// each drop is a whole number of pellets at the scale, a head counting twice; the feet and the far side of the body
			// are a metre apart, so the scale is read to 0.05 of a unit a pellet
			if units := d / (6.6 * tc.scale); math.Abs(units-math.Round(units)) > 0.05*max(1, math.Round(units)) {
				t.Errorf("%s: a drop of %.2f is %.2f pellets of %.2f", tc.name, d, units, 6.6*tc.scale)
			}
			if units := d / 6.6; math.Abs(units-math.Round(units)) < 0.01 {
				t.Errorf("%s: a drop of %.2f is whole pellets of the unscaled 6.6", tc.name, d)
			}
		}
	}
}
