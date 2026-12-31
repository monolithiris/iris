// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// Catches the server's Steel Trap landing away from the client's when it is thrown straight into a body: the sweep took a radius (m_collisionExpandDist_Environment 0.3) the client does not grow a
// body by, so it turned 0.4 m early and landed up to 0.95 m from the client's copy, and a bot at 3 m was not caught. Client: entxf of the flights in run
// 20261103-013435-ng_close (Roadhog at 9.4): last places 0.58 (still falling, y 0.5), 0.61 (y 0.55) and 1.45 (y 0.4, going away at 2.5 m/s) from his axis at 3.9, 3.0 and 1.9 m
// with component 50's drawn offset taken off (tools/flights.py: the trap's flight 0x11A9 has the built-in 0.5 s / 0.4; entxf drew them at 0.46, 0.51, 1.44);
// healthsync -80 at 3.9 and 3.0, nothing at 1.9. The server's in that run: 0.36, 0.75 and 1.71.
func TestSteelTrapStraightIntoABodyLandsWhereTheClientsDoes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		gap, client float64
		catches     bool
	}{{3.9, 0.58, true}, {3.0, 0.61, true}, {1.9, 1.6, false}} {
		s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
			sceneHero{"Alpha", heroNamed(t, "Junkrat"), 0}, sceneHero{"Foe", heroNamed(t, "Roadhog"), 1})
		a, foe := s.order[0], s.order[1]
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(foe, a, [3]float64{0, 0, c.gap})
		look := input{held: true}
		s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{yaw: 32767})})
		press := look
		press.buttons, press.held = 0x10, false
		s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{yaw: 32767})})
		s.drive(1.5, actor{a, steady(look)}, actor{foe, steady(input{yaw: 32767})})
		var at [3]float64
		found := false
		for _, e := range s.a.m.made.Entities() {
			if e.Definition&0xFFFF == 0x103A && !e.Gone() {
				at, found = [3]float64{e.Position.X, e.Position.Y, e.Position.Z}, true
			}
		}
		if !found {
			t.Errorf("gap %v: no trap", c.gap)
			continue
		}
		off := math.Hypot(at[0]-foe.mover.Position[0], at[2]-foe.mover.Position[2])
		pools, _ := s.a.m.bodyPools(foe.body)
		t.Logf("gap %v: trap %.2f m from his axis (client %.2f), pool %v", c.gap, off, c.client, pools.Now)
		if math.Abs(off-c.client) > 0.35 {
			t.Errorf("gap %v: the trap landed %.2f m from his axis, the client's %.2f", c.gap, off, c.client)
		}
		if caught := pools.Now[0] < 600; caught != c.catches {
			t.Errorf("gap %v: caught %v, the client's %v", c.gap, caught, c.catches)
		}
	}
}

// Catches a device flying on from where its tick began after a body turned it (a 25 m/s mine stood 0.4 m in front of the contact), and a radius growing the body. Client: entxf of
// run 20261103-011734 and 013435: the mine into Roadhog at 2.89 and 1.73 m turns 0.53 and 0.45 m from his axis at chest height, then rises at 3 m/s and creeps on at 1.35 m/s.
func TestAMineIntoABodyTurnsOnItsSurface(t *testing.T) {
	t.Parallel()
	for _, gap := range []float64{2.89, 1.73} {
		s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
			sceneHero{"Alpha", heroNamed(t, "Junkrat"), 0}, sceneHero{"Foe", heroNamed(t, "Roadhog"), 1})
		a, foe := s.order[0], s.order[1]
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(foe, a, [3]float64{0, 0, gap})
		look := input{held: true}
		f := actor{foe, steady(input{yaw: 32767})}
		s.drive(0.3, actor{a, steady(look)}, f)
		press := look
		press.buttons, press.held = 0x08, false
		s.drive(0.05, actor{a, steady(press)}, f)
		met := false
		for range 40 {
			s.drive(0.016, actor{a, steady(look)}, f)
			for _, r := range s.a.m.combat.Rockets() {
				if !met && r.Flight.Bounce != nil && r.Flight.Bounce.Entity && len(r.Passed()) > 0 {
					met = true
					d := foe.mover.Position[2] - float64(r.Position[2])
					t.Logf("gap %v: turned %.2f from his axis, velocity %.1f", gap, d, r.Velocity)
					if d < 0.3 || d > 0.7 || r.Velocity[1] < 2 || r.Velocity[2] < 0 {
						t.Errorf("gap %v: turned %.2f from his axis with velocity %.1f, the client's about 0.5 with 3 up, 1.35 on", gap, d, r.Velocity)
					}
				}
			}
		}
		if !met {
			t.Errorf("gap %v: the mine met no body", gap)
		}
	}
}
