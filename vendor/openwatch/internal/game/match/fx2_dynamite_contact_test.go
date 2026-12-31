// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// firstDamage throws Ashe's Dynamite (ability 2) level at a foe a few metres ahead and answers the seconds after the throw at
// which the foe first lost health (0: never in 6 s) and the Dynamite's life.
func dynamiteHit(t *testing.T) (float64, float64) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Ashe"), 0}, sceneHero{"Foe", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 4})
	full := healthOf(s, foe)
	look := input{held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	press := look
	press.buttons, press.held = 0x10, false
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	first, gone := 0.0, 0.0
	for i := 0; i < 300; i++ {
		s.drive(0.02, actor{a, steady(look)}, actor{foe, steady(input{})})
		at := 0.05 + float64(i+1)*0.02
		if first == 0 && healthOf(s, foe) < full {
			first = at
			t.Logf("foe lost %.0f at %.2f s", full-healthOf(s, foe), at)
		}
		if gone == 0 {
			up := false
			for _, m := range s.madeAll() {
				up = up || (m.Definition&0xFFFF == 0x2533 && !m.Gone() && !m.Died())
			}
			if !up && i > 5 {
				gone = at
			}
		}
	}
	return first, gone
}

// Catches: Ashe's Dynamite hurting a foe it flies into (150 = 75 critical at once): it does damage only through its explosion (and burn).
func TestAshesDynamiteDoesNotHurtOnContact(t *testing.T) {
	t.Parallel()
	first, gone := dynamiteHit(t)
	t.Logf("first damage %.2f s, dynamite gone %.2f s", first, gone)
	// The entity outlives its blast by the Wait n4 of 0x1502 (0.3 s; n34 -> n4 -> n60 explosion, onEnd -> n0 destroy) and the ticks to its destroy. DATA: the fuse is #16814 = 2.0 *
	// ruleset (n33), chased from the stick (#1949). CLIENT (run 20261103-013435): landed 33.23, blast 35.33, gone 35.59. A turn off a body only moves the stick.
	if first != 0 && (gone == 0 || first < gone-0.45) {
		t.Fatalf("the foe lost health at %.2f s, before the Dynamite's explosion (it went at %.2f s)", first, gone)
	}
}
