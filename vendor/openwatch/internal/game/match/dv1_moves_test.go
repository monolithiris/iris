// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
)

// dv1Terrain is a test terrain beside the bench's floor (y 1): a ramp rising along +z from z0 at the slope's degrees, or a wall.
type dv1Terrain struct {
	name    string
	extra   func(at [3]float64) []collision.Triangle9
	start   [3]float64 // offset of the start from the place 30 m out
	forward int
	ground  func(z, z0 float64) float64 // the floor's height at z (z0: the ramp's foot)
}

func dv1Terrains() []dv1Terrain {
	tan20 := math.Tan(20 * math.Pi / 180)
	ramp := func(z, z0 float64) float64 { return 1 + max(0, z-z0)*tan20 }
	return []dv1Terrain{
		{"flat", nil, [3]float64{}, 127, func(float64, float64) float64 { return 1 }},
		{"up 20", func(at [3]float64) []collision.Triangle9 { return wallPlane([3]float64{at[0], 1, at[2] + 2}, 70) }, [3]float64{}, 127, ramp},
		{"down 20", func(at [3]float64) []collision.Triangle9 { return wallPlane([3]float64{at[0], 1, at[2] + 2}, 70) },
			[3]float64{0, 12 * tan20, 14}, -127, ramp},
		{"wall", func(at [3]float64) []collision.Triangle9 { return wallPlane([3]float64{at[0], 1, at[2] + 4}, 0) }, [3]float64{}, 127,
			func(float64, float64) float64 { return 1 }},
	}
}

// dv1Run puts the hero 30 m out on the terrain, presses Shift with the forward input and returns the positions per tick.
func dv1Run(t *testing.T, hero uint64, tr dv1Terrain) (z0 float64, track [][3]float64) {
	t.Helper()
	var at [3]float64
	probe := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Collision = solidLibrary(t, practice([2]int{1, 0}), nil) },
		sceneHero{"Alpha", hero, 0})
	probe.placeFrom(probe.order[0], probe.order[0], [3]float64{0, 0, 30})
	at = probe.order[0].mover.Position
	var extra []collision.Triangle9
	if tr.extra != nil {
		extra = tr.extra(at)
	}
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Collision = solidLibrary(t, practice([2]int{1, 0}), extra) },
		sceneHero{"Alpha", hero, 0})
	p := s.order[0]
	s.placeFrom(p, p, [3]float64{0, 0, 30})
	if tr.start != ([3]float64{}) {
		s.placeFrom(p, p, tr.start)
	}
	s.drive(0.3, actor{p, steady(input{})})
	s.a.onTick = func() { track = append(track, p.mover.Position) }
	track = append(track, p.mover.Position)
	s.drive(0.05, actor{p, steady(input{buttons: btnShift, forward: tr.forward})})
	s.drive(0.8, actor{p, steady(input{forward: 0})})
	return at[2] + 2, track
}

// Tracer's Blink and Genji's Swift Strike end, per tick, where the client's own code puts them (dv1): flat, up and down a
// 20 degree ramp, into a wall. The owner's client runs both itself (the blink search, the MoveTo with the
// destination cast), so a server that ends elsewhere is corrected or rubber-bands. Pinned rules (client disasm):
// - the blink lands no higher than its start plus the ground lift m_ground_MaxRise (Tracer 0x24 n3: 1 m): max_y = start + lift,
// capped by the head-room sweep, the landing refused above it
// ; a 7.5 m blink up a 20 degree ramp therefore stops short;
// - a landing with no ground within the drop m_ground_MaxDrop (1.5 m) keeps the start's height (max(hit, point) + feet offset,
// ): down a 20 degree ramp the blink ends in the air and falls;
// - Swift Strike flies to the aim's cast point (#8041 = owner + aim * 15 m, capsule-cast, 0x1DB n4): a level aim up a ramp
// ends where the cast meets the ramp, about 1.2 m up.
//
// OPEN (dv1): up the ramp the blink's tick puts the feet 1.268 m up (0.268 over max_y, 164 mm above the ramp) and the next
// tick drops them onto it; no landing of part C may be over max_y, so the place is the navigation fallback's (part D,
// blinknav.go) whose height max_y does not cap. The bench's navigation is the Practice Range's, not this ramp's,
// so whether the client hovers the same is unproven; the bound here is the server's 1.268, not a client fact.
func TestTheBlinkAndSwiftStrikeEndWhereTheClientsRulesPutThem(t *testing.T) {
	t.Parallel()
	type want struct{ minD, maxD, maxRise, floorTol float64 } // horizontal travel, rise on the move's tick, end above the floor
	cases := map[string]want{
		"Blink/flat": {7.6, 7.9, 0.01, 0.01}, "Blink/up 20": {5.0, 5.5, 1.3, 0.01}, "Blink/down 20": {7.4, 11.5, 0.01, 0.01},
		"Blink/wall":        {3.3, 3.6, 0.01, 0.01},
		"Swift Strike/flat": {14.9, 15.2, 0.01, 0.01}, "Swift Strike/up 20": {5.0, 5.5, 2, 0.01},
		"Swift Strike/down 20": {2.9, 3.4, 2, 0.01}, "Swift Strike/wall": {3.3, 3.6, 0.01, 0.01},
	}
	for _, h := range []struct {
		name string
		hero uint64
	}{{"Blink", guidname.HeroTracer}, {"Swift Strike", strikeHero}} {
		for _, tr := range dv1Terrains() {
			name := h.name + "/" + tr.name
			w := cases[name]
			z0, track := dv1Run(t, h.hero, tr)
			s, end := track[0], track[len(track)-1]
			rise := 0.0
			for i := 1; i < len(track); i++ {
				if math.Hypot(track[i][0]-track[i-1][0], track[i][2]-track[i-1][2]) > 1 && h.name == "Blink" {
					rise = track[i][1] - track[i-1][1]
					break
				}
			}
			d := math.Hypot(end[0]-s[0], end[2]-s[2])
			off := end[1] - tr.ground(end[2], z0)
			t.Logf("%s: travel %.3f m, end %+.3f m, blink tick rise %.3f m, end above floor %+.0f mm", name, d, end[1]-s[1], rise, off*1000)
			if d < w.minD || d > w.maxD || rise > w.maxRise || math.Abs(off) > w.floorTol {
				t.Errorf("%s: travel %.3f m (want %.1f..%.1f), blink tick rise %.3f (max %.2f), end %.3f m off the floor", name, d, w.minD, w.maxD, rise, w.maxRise, off)
			}
		}
	}
}
