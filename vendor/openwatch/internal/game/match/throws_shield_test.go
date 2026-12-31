// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches (issue 692): a thrown device whose impact harms no enemy flying through an enemy's raised shield and turning at the player behind
// it. The Steel Trap, the Concussion Mine and Torbjörn's turret bounce off the shield, as their cast filters test its hit volumes;
// Sombra's Translocator, whose filter does not, still flies through.
func TestThrownDevicesBounceOffARaisedShield(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, hero string
		buttons    int
		through    bool
	}{
		{"Steel Trap", "Junkrat", btnAbility2, false},
		{"Concussion Mine", "Junkrat", btnShift, false},
		{"turret", "Torbjörn", btnShift, false},
		{"Translocator", "Sombra", btnAbility2, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sizes := [2]int{1, 1}
			s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice(sizes)) },
				sceneHero{"Holder", heroNamed(t, "Reinhardt"), 0}, sceneHero{"Thrower", heroNamed(t, c.hero), 1})
			rein, thrower := s.order[0], s.order[1]
			s.placeFrom(rein, rein, [3]float64{0, 0, 30})
			s.placeFrom(thrower, rein, [3]float64{0, 0, 3})
			at := rein.mover.Position
			at[1] += bodyMiddle(s, rein)
			yaw, pitch := aimFromEye(thrower, at)
			tick := func(buttons int) {
				s.drive(0.016, actor{rein, steady(input{yaw: hk20Yaw(rein, thrower), buttons: btnSecondary, held: true})},
					actor{thrower, steady(input{yaw: yaw, pitch: pitch, buttons: buttons, held: true})})
			}
			for range 60 {
				tick(0)
			}
			ahead := func(p [3]float64) float64 {
				return math.Hypot(p[0]-rein.mover.Position[0], p[2]-rein.mover.Position[2])
			}
			shield := 0.0
			for _, e := range s.a.m.made.Entities() {
				if e.Definition == guidname.EntityBarrierField {
					shield = ahead([3]float64{e.Position.X, e.Position.Y, e.Position.Z})
				}
			}
			if shield == 0 {
				t.Fatal("Reinhardt has no shield up")
			}
			nearest, seen := math.Inf(1), false
			for i := range 60 {
				if i < 3 {
					tick(c.buttons)
				} else {
					tick(0)
				}
				for _, r := range s.a.m.combat.Rockets() {
					seen, nearest = true, min(nearest, ahead([3]float64(r.Position)))
				}
			}
			if !seen {
				t.Fatal("nothing was thrown")
			}
			if through := nearest < shield-0.1; through != c.through {
				t.Errorf("it came as near as %.2f m to Reinhardt, his shield is %.2f m ahead: flew through %v, want %v", nearest, shield, through, c.through)
			}
		})
	}
}
