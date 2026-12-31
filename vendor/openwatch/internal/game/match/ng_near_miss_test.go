// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"testing"
)

// A direct-hit shot passing a fresh standing Roadhog 20 m away (6 m for Junkrat) meets him as the live server did in run
// 20261103-033546-nl_fresh (correction always, a new bot after each hit): Pharah's rocket at 0.70 m off the aim line -120, Zenyatta's
// orb at 0.81 -48, Sigma's rock at 0.50 -70 (client healthsync); Junkrat's grenade at 0.80 stopped at his axis, 120 (run
// 20261103-014846, its first shot at a fresh bot). No row asserts a miss: every earlier near miss (ng_radius after Sigma's 0.67 hit,
// f_rock after two hits) met a Roadhog a hit had knocked (TestSigmasRockKnocksItsTargetSoARowsLaterShotsMiss), and in
// nl_fresh the client's own copies of Pharah's rocket at 0.80 and Zenyatta's orb at 0.91 burst on him where this server, and this
// scene, miss (open: the client's contact is within about 0.05 m of the server's stance edge).
func TestADirectShotBesideAFreshBodyMeetsItAsTheLiveServerDid(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		hero          string
		off, distance float64
		hits          bool
		buttons       int
	}{{"Pharah", 0.70, 20, true, 0x01}, {"Zenyatta", 0.81, 20, true, 0x01}, {"Sigma", 0.50, 20, true, zBtnE}, {"Junkrat", 0.80, 6, true, 0x01}} {
		s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
			sceneHero{"Alpha", heroNamed(t, c.hero), 0}, sceneHero{"Foe", heroNamed(t, "Roadhog"), 1})
		a, foe := s.order[0], s.order[1]
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(foe, a, [3]float64{-c.off, 0, c.distance}) // the side the run's rays passed him on
		look := input{held: true}
		s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{yaw: 32767})})
		press := look
		press.buttons, press.held = c.buttons, false
		s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{yaw: 32767})})
		s.drive(2.0, actor{a, steady(look)}, actor{foe, steady(input{yaw: 32767})})
		pools, _ := s.a.m.bodyPools(foe.body)
		t.Logf("%s at %.2f m: pool %v", c.hero, c.off, pools.Now)
		if hit := pools.Now[0] < 600; hit != c.hits {
			t.Errorf("%s at %.2f m off his axis: hit %v, the client's %v (pool %v)", c.hero, c.off, hit, c.hits, pools.Now)
		}
	}
}

// The client's own copies of Pharah's rocket at 0.80 m and Zenyatta's orb at 0.91 m off a fresh Roadhog's axis burst on him (run
// 20261103-033546-nl_fresh, entxf; their flights are the eye line once component 50's drawn muzzle offset has decayed): the server
// meets him too. NT_RAD_SWEEP=1 logs the outcome for each offset the confirming run fires at.
func TestAPredictedShotMeetsAFreshBodyWhereTheClientsCopyBurst(t *testing.T) {
	t.Parallel()
	type row struct {
		hero string
		off  float64
	}
	rows := []row{{"Pharah", 0.80}, {"Zenyatta", 0.91}}
	if os.Getenv("NT_RAD_SWEEP") != "" {
		rows = nil
		for _, h := range []string{"Pharah", "Zenyatta"} {
			for _, off := range []float64{0.75, 0.85, 0.95, 1.0, 1.05, 1.1, 1.15, 1.2, 1.3} {
				rows = append(rows, row{h, off})
			}
		}
	}
	for _, c := range rows {
		s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
			sceneHero{"Alpha", heroNamed(t, c.hero), 0}, sceneHero{"Foe", heroNamed(t, "Roadhog"), 1})
		a, foe := s.order[0], s.order[1]
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(foe, a, [3]float64{-c.off, 0, 20})
		look := input{held: true}
		s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{yaw: 32767})})
		press := look
		press.buttons, press.held = 0x01, false
		s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{yaw: 32767})})
		s.drive(2.0, actor{a, steady(look)}, actor{foe, steady(input{yaw: 32767})})
		pools, _ := s.a.m.bodyPools(foe.body)
		t.Logf("%s at %.2f m: pool %v", c.hero, c.off, pools.Now)
		if os.Getenv("NT_RAD_SWEEP") == "" && pools.Now[0] >= 600 {
			t.Errorf("%s at %.2f m off his axis: the server misses where the client's copy burst (pool %v)", c.hero, c.off, pools.Now)
		}
	}
}
