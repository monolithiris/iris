// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: Winston's Jump Pack landing hurting an enemy at the landing for less than retail's 50 (the user's retail fact,
// 2026-11-18). Its landing (058:10A n12 transition[0] -> n11 -> n13 -> n56) begins the TrackTargets n16 (radius 5), whose
// ModifyHealth n15 deals d <= 1 ? #476 : max(#476 * (1 - (d - 1) / 4), 1) at the distance d from Winston (floats [1, 4]):
// the full 50 within a metre, falling off to 1 at 5 m. The live rows that took 0-1 had the bot 4-6 m ahead of a leap that
// lands about 16 m ahead.
func TestWinstonsJumpPackLandingHurtsAnEnemyBesideIt(t *testing.T) {
	t.Parallel()
	const winston uint64 = 0x02E0000000000009
	leap := func(enemyAt *[3]float64) (*scene, *Player, *Player) {
		s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
			sceneHero{"Winston", winston, 0}, sceneHero{"Target", tankHero, 1})
		w, enemy := s.order[0], s.order[1]
		s.placeFrom(w, w, [3]float64{0, 0, 30})
		if enemyAt != nil {
			s.placeFrom(enemy, w, *enemyAt)
		} else {
			s.placeFrom(enemy, w, [3]float64{40, 0, 0}) // out of the way
		}
		return s, w, enemy
	}
	// where the leap lands: the first tick on the ground after it left it
	s, w, _ := leap(nil)
	start, landed, aired, inAir := w.mover.Position, [3]float64{}, false, 0.0
	for i := 0; i < 160 && landed == ([3]float64{}); i++ {
		s.drive(0.016, actor{w, steady(input{buttons: btnShift})})
		if w.mover.Position[1] > start[1]+0.5 {
			aired = true
		} else if aired {
			landed = w.mover.Position
		}
	}
	if !aired || landed == ([3]float64{}) {
		t.Fatalf("no leap: Winston at %v from %v", w.mover.Position, start)
	}
	off := [3]float64{landed[0] - start[0] + 0.3, 0, landed[2] - start[2]}
	t.Logf("the leap lands %.2f m ahead; the enemy stands 0.3 m beside it", landed[2]-start[2])

	// the flight's TrackTargets n20 (radius 4, under the flight's MovementMod n12) hurts an enemy it passes for 1 (ModifyHealth
	// n21, with a knockback ring): the enemy beside the landing is in its reach on the way down, so the landing's hit is the loss
	// after the last tick in the air
	s, w, enemy := leap(&off)
	before := healthOf(s, enemy)
	inAir, aired = before, false
	for i := 0; i < 156; i++ {
		s.drive(0.016, actor{w, steady(input{buttons: btnShift})}, actor{enemy, steady(input{})})
		if up := w.mover.Position[1] > start[1]+0.5; up || !aired {
			aired = aired || up
			inAir = healthOf(s, enemy)
		}
	}
	if flight := before - inAir; flight > 1 {
		t.Errorf("the enemy lost %.1f in the flight: want at most the flight's 1 (n21)", flight)
	}
	if lost := inAir - healthOf(s, enemy); lost < 45 || lost > 50 {
		t.Errorf("the enemy at the landing lost %.1f: want about 50 (retail; the full amount within a metre)", lost)
	}
}
