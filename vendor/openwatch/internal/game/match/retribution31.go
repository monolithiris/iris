// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/collision"
)

// standReach is how far from a place the nearest ground a unit can stand on and walk from is looked for. INFERRED.
const standReach = 12.0

// wedgeRoom is how far round a place a unit must be able to walk (wedgeRoom-1 m of it: walkRoom) for the place to be ground it
// can walk from. INFERRED.
const wedgeRoom = 4.0

// standing is the place nearest at (rings 1 m apart, out to reach; from up to above metres over it to 3 m under) with safe
// ground a unit can walk from; false with none.
func (m *Match) standing(at [3]float64, above, reach float64) ([3]float64, bool) {
	w := m.collisionWorld()
	if w == nil {
		return at, false
	}
	for r := 0.0; r <= reach; r++ {
		steps := max(1, int(2*math.Pi*r))
		for i := 0; i < steps; i++ {
			s, c := math.Sincos(float64(i) / float64(steps) * 2 * math.Pi)
			x, z := at[0]+r*s, at[2]+r*c
			g, ok := w.Ground(x, z, at[1]+above, at[1]-3, collision.Mover)
			if !ok || g.Normal[1] < 0.6 {
				continue
			}
			p := [3]float64{x, g.Y, z}
			// round 35: the room on the map's own floor too (towardGround): the terrace quay's deck at 212 -0.2 -21 had room
			// with its objects and none without
			if m.safeGround(p) && roomAt(w, p) && walkRoom(w, p, wedgeRoom) >= wedgeRoom-1 &&
				walkRoom(m.baseWorld(), p, wedgeRoom) >= wedgeRoom-1 {
				return p, true
			}
		}
	}
	return at, false
}

// roomAt reports whether a unit can walk from the place: of eight 1 m steps, at least two have ground within a knee's height
// and no wall at knee and chest height.
func roomAt(w *collision.World, at [3]float64) bool {
	open := 0
	for i := 0; i < 8 && open < 2; i++ {
		s, c := math.Sincos(float64(i) * math.Pi / 4)
		g, ok := w.Ground(at[0]+s, at[2]+c, at[1]+0.7, at[1]-0.7, collision.Mover)
		if !ok || g.Normal[1] < 0.6 {
			continue
		}
		blocked := false
		for _, h := range []float64{0.5, 1.2} {
			if _, _, hit := w.RayHit([3]float64{at[0], at[1] + h, at[2]}, [3]float64{s, 0, c}, 1, collision.Mover, nil); hit {
				blocked = true
			}
		}
		if !blocked {
			open++
		}
	}
	return open >= 2
}

// walkRoom walks a grid of 1 m cells from the place as a body of the units' team (1) walks it (ground within a knee's height under each cell, no wall at
// knee and chest height between two cells), out to limit metres, and returns how far from the place the farthest cell is.
func walkRoom(w *collision.World, from [3]float64, limit float64) float64 {
	type cell [2]int
	height := map[cell]float64{{0, 0}: from[1]}
	queue := []cell{{0, 0}}
	farthest := 0.0
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		y := height[c]
		at := [3]float64{from[0] + float64(c[0]), y, from[2] + float64(c[1])}
		d := math.Hypot(at[0]-from[0], at[2]-from[2])
		farthest = math.Max(farthest, d)
		if d >= limit {
			return farthest
		}
		for _, n := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			next := cell{c[0] + n[0], c[1] + n[1]}
			if _, seen := height[next]; seen {
				continue
			}
			g, ok := w.Ground(from[0]+float64(next[0]), from[2]+float64(next[1]), y+0.7, y-0.7, collision.Team1)
			if !ok || g.Normal[1] < 0.6 {
				continue
			}
			blocked := false
			for _, h := range []float64{0.5, 1.2} {
				if _, _, hit := w.RayHit([3]float64{at[0], y + h, at[2]}, [3]float64{float64(n[0]), 0, float64(n[1])}, 1, collision.Team1, nil); hit {
					blocked = true
				}
			}
			if !blocked {
				height[next] = g.Y
				queue = append(queue, next)
			}
		}
	}
	return farthest
}

// groundUnder is the ground under a place, from 2 m over it to 3 m under; false with none (or no world).
func (m *Match) groundUnder(at [3]float64) ([3]float64, bool) {
	w := m.collisionWorld()
	if w == nil {
		return at, true
	}
	g, ok := w.Ground(at[0], at[2], at[1]+2, at[1]-3, collision.Mover)
	return [3]float64{at[0], g.Y, at[2]}, ok
}
