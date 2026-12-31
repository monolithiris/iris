// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// dynamiteLife throws Ashe's Dynamite (ability 2) at the floor ahead, and, when shoot is set, fires the rifle at it 0.4 s after
// the throw; it answers the seconds after the throw that the made Dynamite entity (0x2533) is gone (0 if it stands after 5 s).
// ffa plays it in a Deathmatch.
func dynamiteLife(t *testing.T, shoot, ffa bool) float64 {
	t.Helper()
	var s *scene
	if ffa {
		s = deathmatchScene(t, heroNamed(t, "Ashe"), tankHero)
		s.placeFrom(s.order[1], s.order[0], [3]float64{0, 0, -40}) // behind her, out of the rifle's way
	} else {
		s = newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 0})) },
			sceneHero{"Alpha", heroNamed(t, "Ashe"), 0})
	}
	a := s.order[0]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)})
	press := look
	press.buttons, press.held = 0x10, false
	s.drive(0.05, actor{a, steady(press)})
	s.drive(0.4, actor{a, steady(look)})
	standing := func() bool {
		for _, m := range s.madeAll() {
			if m.Definition&0xFFFF == 0x2533 && !m.Gone() && !m.Died() {
				return true
			}
		}
		return false
	}
	if shoot {
		for _, m := range s.madeAll() {
			if m.Definition&0xFFFF == 0x2533 {
				yaw, pitch, _ := toward(a, [3]float64{m.Position.X, m.Position.Y, m.Position.Z})
				s.drive(0.2, actor{a, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})})
			}
		}
	}
	for i := 0; i < 250; i++ {
		s.drive(0.02, actor{a, steady(look)})
		if !standing() {
			return 0.45 + float64(i+1)*0.02
		}
	}
	return 0
}

// Catches: Ashe's Dynamite ignoring her own shots (it exploded only on its fuse), in a match of teams and in a Deathmatch. A shot
// at the thrown Dynamite is a hit on a made entity (its hit volumes), the hit is kept off it (unkillable) and tells its graph
// "blocked" (0x0C8) whose entry n28 of graph 0x1502 starts the explosion when the attacker is its owner.
func TestAshesShotDetonatesHerDynamite(t *testing.T) {
	t.Parallel()
	for _, ffa := range []bool{false, true} {
		fuse := dynamiteLife(t, false, ffa)
		shot := dynamiteLife(t, true, ffa)
		t.Logf("free-for-all %v: fuse %.2f s, shot %.2f s", ffa, fuse, shot)
		if shot == 0 || shot > 1.5 || (fuse != 0 && shot > fuse-0.3) {
			t.Errorf("free-for-all %v: a shot at the Dynamite ended it at %.2f s, its fuse ends it at %.2f s", ffa, shot, fuse)
		}
	}
}
