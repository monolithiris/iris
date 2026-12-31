// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// TestSigmasRockKnocksItsTargetSoARowsLaterShotsMiss replays the row nt_final/f_rock (run 20261103-022737): Sigma's rock four
// times at one passive Roadhog 20 m ahead, aimed on his axis, then 0.3, 0.5 and 0.6 m to one side. CLIENT healthsync: 600 -> 530
// -> 460, then nothing (that build's server: its later misses were its thin ray, not stock, b63c28017). Each hit knocks him (1BBB
// n9's direct package): back along the flight on his axis, aside away from the flight off it, so the third and fourth rocks pass a
// body that is no longer where the row aimed, and their misses say nothing about how wide the rock meets a body. The rock still
// lands its direct hit (30) and its blast (40).
//
// The knock is two pushes: the impact's (1BBB n9 m_projectileImpact: push 6, floor 3, about the rock's own entity #20360, the
// volley's m_out_ProjectileID, so about where it lands: shotKnockOf) and the blast's (push 5, floor 1). With the blast's alone
// a hit moved him 1.47 m and the target fell straight down into the get-up of 0x224E; with both he is thrown about 4.5 m.
func TestSigmasRockKnocksItsTargetSoARowsLaterShotsMiss(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Sigma"), 0}, sceneHero{"Foe", heroNamed(t, "Roadhog"), 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 20})
	// The rock is the server's alone (1BBB n9 m_localPrediction=0, nt_late): the run's healthsync showed the thin-ray server of that build,
	// not a stock fact. With nt_rad's body radius m_collisionExpandDist (0.9 here; client-verified for Pharah and Zenyatta, INFERRED for the
	// rock) the third and fourth rocks met the body the blast alone knocked; thrown by both pushes he is off their lines: no direct
	// hit (30), at most the third's blast edge (20.4 here). Neither has a client reference. The knock itself is what this test holds.
	want := []float64{530, 460}
	last := 0.0
	for i, yaw := range []int{0, 156, 261, 313} { // 521.5 s16 units per metre at 20 m, as the row
		before := foe.mover.Position
		look := input{held: true, yaw: yaw}
		s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{yaw: 32767})})
		press := look
		press.buttons, press.held = zBtnE, false
		s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{yaw: 32767})})
		s.drive(11, actor{a, steady(look)}, actor{foe, steady(input{yaw: 32767})})
		pools, _ := s.a.m.bodyPools(foe.body)
		moved := [2]float64{foe.mover.Position[0] - before[0], foe.mover.Position[2] - before[2]}
		t.Logf("rock %d (yaw %d): pool %v, he moved %.2f, %.2f", i, yaw, pools.Now, moved[0], moved[1])
		if i < len(want) && pools.Now[0] != want[i] {
			t.Errorf("rock %d: pool %v, the client's %v", i, pools.Now[0], want[i])
		}
		if i >= len(want) && last-pools.Now[0] >= 30 {
			t.Errorf("rock %d: dealt %.1f, want no direct hit on a body thrown off its line (under 30)", i, last-pools.Now[0])
		}
		last = pools.Now[0]
		if i == 0 && (moved[1] < 4 || moved[1] > 5) {
			t.Errorf("rock 0 moved him %.2f m back, want the impact's and the blast's push (about 4.5)", moved[1])
		}
	}
}
