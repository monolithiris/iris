// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
)

// matrixShot is what Baptiste's primary took from a foe 10 m ahead in 1.5 s of held fire, with his Amplification Matrix placed
// between them first (amp) or not.
func matrixShot(t *testing.T, amp bool) (lost float64, placed bool) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Baptiste", heroNamed(t, "Baptiste"), 0}, sceneHero{"Foe", tankHero, 1})
	b, o := s.order[0], s.order[1]
	s.placeFrom(b, b, [3]float64{0, 0, 30})
	s.placeFrom(o, b, [3]float64{0, 0, 10})
	at := o.mover.Position
	at[1] += 1
	yaw, pitch, _ := toward(b, at)
	look := input{yaw: yaw, pitch: pitch, held: true}
	s.drive(0.3, actor{b, steady(look)}, actor{o, steady(input{held: true})})
	if amp {
		if _, err := s.a.m.FillUltimate(b, 1); err != nil {
			t.Fatal(err)
		}
		down := look
		down.pitch = 3000 // the matrix stands where the aim meets the floor, a few metres ahead
		s.drive(0.1, actor{b, steady(input{buttons: btnUltimate, yaw: yaw, pitch: down.pitch, held: true})}, actor{o, steady(input{held: true})})
		s.drive(0.5, actor{b, steady(down)}, actor{o, steady(input{held: true})})
		s.drive(0.05, actor{b, steady(input{buttons: btnPrimary, yaw: yaw, pitch: down.pitch})}, actor{o, steady(input{held: true})})
		s.drive(0.6, actor{b, steady(look)}, actor{o, steady(input{held: true})})
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF == 0x2B50 && !e.Gone() {
				placed = true
			}
		}
	}
	before := healthOf(s, o)
	s.drive(1.5, actor{b, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})}, actor{o, steady(input{held: true})})
	return before - healthOf(s, o), placed
}

// Catches: the Amplification Matrix placed and doing nothing (PR #110: "his ult does nothing yet when spawned"). The matrix 0x2B50
// runs 0x1909, whose CombatModFilter states n9 and n12 add 1 to the healing dealt (0x...319) and the damage dealt (0x...317) of what
// it modifies, refusing strikes tagged NoDamageBoost (0x3FCE) or NoAmpMatrix (0x54AA): Baptiste's own shots through it hurt twice as
// much as without it.
func TestBaptistesShotsThroughHisMatrixHurtTwiceAsMuch(t *testing.T) {
	t.Parallel()
	plain, _ := matrixShot(t, false)
	amped, placed := matrixShot(t, true)
	if !placed {
		t.Fatal("the matrix was not placed")
	}
	if plain <= 0 {
		t.Fatalf("his fire took %.1f without the matrix", plain)
	}
	if amped < 1.8*plain {
		t.Errorf("through the matrix his fire took %.1f, without it %.1f: want twice as much", amped, plain)
	}
}
