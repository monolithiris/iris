// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: a Reinhardt who walks his raised barrier into Pharah's rockets taking their splash through it. The rocket's step meets
// the barrier where the shooter's client drew it (combat.shownTo, 130 ms back) and bursts on it there; the blast's sight test took
// the barrier where it stands now, carried forward past the burst point, so nothing stood between the burst and him. Standing
// still, or with no view delay, the barrier took it all. Fails without the rewound sight test in combat.rocketSight.
// Brigitte at 200 ms: her barrier stands nearer her body than Reinhardt's, and the view delay is the longest a client claims
// (interpolation and half the round trip at most 200 ms): the rewound barrier and its burst point fall farthest back toward where her
// body is now.
func TestAnAdvancingBarrierStopsTheSplashOfTheRocketsItTakes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		hero   string
		delay  int // Pharah's view delay, ms
		raised bool
	}{
		{"Reinhardt open", "Reinhardt", 130, false}, {"Reinhardt barrier", "Reinhardt", 130, true},
		{"Brigitte open", "Brigitte", 200, false}, {"Brigitte barrier", "Brigitte", 200, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
				sceneHero{"Pharah", heroNamed(t, "Pharah"), 0}, sceneHero{c.hero, heroNamed(t, c.hero), 1})
			ph, r := s.order[0], s.order[1]
			s.placeFrom(ph, ph, [3]float64{0, 0, 30})
			s.placeFrom(r, ph, [3]float64{0, 0, 20})
			hold := input{yaw: hk20Yaw(r, ph)}
			if c.raised {
				hold.buttons, hold.held = btnSecondary, true
			}
			aim := input{yaw: hk20Yaw(ph, r), delay: c.delay}
			s.drive(1.2, actor{ph, steady(aim)}, actor{r, steady(hold)})
			before := healthOf(s, r)
			walk := hold
			walk.forward = 127
			fire := aim
			fire.buttons, fire.held = btnPrimary, true
			s.drive(2.5, actor{ph, steady(fire)}, actor{r, steady(walk)})
			lost := before - healthOf(s, r)
			switch {
			case !c.raised && lost <= 0:
				t.Fatalf("the rockets never hurt an open %s: the setup aims wrong", c.hero)
			case c.raised && lost != 0:
				t.Errorf("%s lost %.0f behind the raised barrier while walking it into the rockets", c.hero, lost)
			}
		})
	}
}

// The rocket's authored impact (0x23 UID 17) is 40. Its explosion adds 80 at the barrier.
func TestRocketDirectHitDamagesABarrierWithImpactAndSplash(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Pharah", heroNamed(t, "Pharah"), 0}, sceneHero{"Reinhardt", heroNamed(t, "Reinhardt"), 1})
	shooter, holder := s.order[0], s.order[1]
	s.placeFrom(shooter, shooter, [3]float64{0, 0, 30})
	s.placeFrom(holder, shooter, [3]float64{0, 0, 8})
	idle := input{yaw: hk20Yaw(shooter, holder)}
	raise := actor{holder, steady(input{yaw: hk20Yaw(holder, shooter), buttons: btnSecondary, held: true})}
	s.drive(1.5, actor{shooter, steady(idle)}, raise)
	barriers := s.madeOf(0x040000000000011A)
	if len(barriers) != 1 {
		t.Fatalf("made %d barriers, want one", len(barriers))
	}
	vitals := s.a.m.combat.Vitals(barriers[0].ID)
	if vitals == nil {
		t.Fatal("the barrier has no health pools")
	}
	barrierHP, holderHP := vitals.Total(), healthOf(s, holder)
	fire := idle
	fire.buttons, fire.held = btnPrimary, true
	s.drive(0.05, actor{shooter, steady(fire)}, raise)
	s.drive(0.6, actor{shooter, steady(idle)}, raise)
	if lost := barrierHP - vitals.Total(); lost != 120 {
		t.Errorf("the rocket took %v barrier health, want 120", lost)
	}
	if lost := holderHP - healthOf(s, holder); lost != 0 {
		t.Errorf("the rocket took %v health behind the barrier, want 0", lost)
	}
}
