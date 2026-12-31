// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/contacts"
	"openwatch/internal/game/nav"
)

// The blink search's fourth part, the navigation fallback, after
// commit c6a7e5c6 internal/game/mover/blinknav.go, re-read at its entry (: on the ground after
// a landing that was not walkable the divisor is the float, else cfg +4; the part is skipped when the distance
// found over it is not under cfg +0, or when the map's navigation getter answers none): when the
// distance the landing found, over the divisor (cfg +4, the action's m_pathingPreference; mover.blink.ground_divisor on the ground after
// a landing that was not walkable), is under the blink's distance and the map has navigation, the
// client walks the navigation's floor mover.blink.nav_walks times from the body's point shifted
// sideways by 0, -1, +1, -2, +2 times a voxel's diagonal (the side axis direction x up times the voxel's size times
// mover.blink.nav_diagonal), each walk mover.blink.nav_reach longer than the distance; a shifted start is first checked by a ray
// from the body lifted half the stand height (mover +0x430) to it lifted as much. A walk's last point counts as its horizontal
// distance from the body less half its shift, when that beats the best so far and the walk has more than one point, and when
// rays along its points (all of a walk of up to five, else the first, those near mover.blink.nav_sample, twice and thrice that of
// the way, and the last; each lifted the half height less a voxel's height) and up from each by half the capsule's upper sphere
// height hit nothing; a hit after the second point keeps the point before it, and the last point's own ray up must be
// clear too. When the best times the divisor beats the distance the landing found, the body goes there, brought back to the
// distance from the body (in 3D) when the best is over it.

// SetNavigation gives the mover its map's navigation (nil: none; the blink's fallback is then skipped, as the client skips it).
func (m *Mover) SetNavigation(g *nav.Grid) {
	m.nav = nil
	if g != nil {
		m.nav = g
	}
}

// floorWalker is the navigation the fallback walks (nav.Grid; a test records its walks for the client's golden).
type floorWalker interface {
	WalkFloor(start, end [3]float32) nav.FloorWalk
}

// blinkFound is what the first three parts of the search found, for the fallback.
type blinkFound struct {
	out                contacts.V3 // where the body goes so far (the feet)
	found              float32     // how far, horizontally from the body
	walk, airborne     bool        // the landing was on walkable ground; the body was in the air
	body, direction    contacts.V3
	distance, fallback float32
	upper              float32 // the capsule's upper sphere centre above the body
}

// blinkFallback is the navigation fallback's answer: f.out when it does not apply or finds nothing better.
func (m *Mover) blinkFallback(f blinkFound) contacts.V3 {
	rs := m.r.blink
	divisor := f.fallback
	if !f.airborne && !f.walk {
		divisor = rs.groundDivisor
	}
	if m.nav == nil || !(float32(f.found/divisor) < f.distance) {
		return f.out
	}
	B, D := f.body, f.direction
	side := contacts.V3{D[2], 0, -D[0]} // direction x up, lane by lane
	side = vMul(nav.VoxelXZ, side)
	side = contacts.V3{float32(side[0] * rs.navDiagonal), float32(side[1] * rs.navDiagonal), float32(side[2] * rs.navDiagonal)}
	liftBy := contacts.V3{0, float32(float32(m.values.StandHeight) * 0.5), 0}
	lift := vAdd(liftBy, B)
	offset := contacts.V3{0, float32(liftBy[1] - nav.VoxelY), 0}
	head := contacts.V3{0, float32(f.upper * 0.5), 0}
	distanceTo := func(p contacts.V3) float32 {
		v := vSub(contacts.V3{p[0], B[1], p[2]}, B)
		s := vDot(v, v)
		if !(s > flatTiny) {
			return 0
		}
		return float32(s * newtonRsqrt(s))
	}
	var best float32
	bestPoint := B
	var lateral float32
	step := float32(-1)
	for i := 0; i < rs.navWalks; i++ {
		shift := float32(float32(i) * step)
		step = -step
		lateral = float32(lateral + shift)
		start := vAdd(vMul(lateral, side), B)
		end := vAdd(vMul(float32(rs.navReach+f.distance), D), start)
		if i != 0 && m.blinkBlocked(lift, vAdd(start, liftBy)) {
			continue
		}
		walk := m.nav.WalkFloor(start, end)
		points := make([]contacts.V3, 0, len(walk.Points)+1)
		for _, p := range walk.Points {
			points = append(points, contacts.V3(p))
		}
		points = append(points, contacts.V3(walk.Point))
		penalty := float32(float32(math.Abs(float64(lateral))) * 0.5)
		candidate := float32(distanceTo(contacts.V3(walk.Point)) - penalty)
		if !(candidate > best) || len(points) <= 1 {
			continue
		}
		checked := points
		if len(points) > 5 {
			checked = nil
			stride := float32(float32(len(points)) * rs.navSample)
			var along float32
			index := 0
			for len(checked) != 4 {
				checked = append(checked, points[index])
				along = float32(along + stride)
				index = int(along)
				if index >= len(points) {
					break
				}
			}
			checked = append(checked, points[len(points)-1])
		}
		point := contacts.V3(walk.Point)
		previous := lift
		rejected := false
		for k, c := range checked {
			at, next := vAdd(previous, offset), vAdd(c, offset)
			if m.blinkBlocked(at, next) || m.blinkBlocked(next, vAdd(head, next)) {
				if k < 2 {
					rejected = true
				} else {
					candidate, point = float32(distanceTo(previous)-penalty), previous
				}
				break
			}
			previous = c
		}
		if rejected {
			continue
		}
		if last := vAdd(previous, offset); m.blinkBlocked(last, vAdd(head, last)) {
			continue
		}
		best, bestPoint = candidate, point
	}
	if !(float32(best*divisor) > f.found) {
		return f.out
	}
	if best > f.distance {
		away := vSub(bestPoint, B)
		if s := vDot(away, away); s >= flatTiny {
			k := newtonRsqrt(s)
			for lane := range bestPoint {
				bestPoint[lane] = float32(float32(float32(k*away[lane])*f.distance) + B[lane])
			}
		}
	}
	return bestPoint
}

// blinkBlocked reports whether a ray from one point to another meets the map (the search's zero-radius sweeps with the body's
// category).
func (m *Mover) blinkBlocked(from, to contacts.V3) bool {
	d := vSub(to, from)
	length := math.Sqrt(float64(d[0])*float64(d[0]) + float64(d[1])*float64(d[1]) + float64(d[2])*float64(d[2]))
	if length == 0 {
		return false
	}
	direction := [3]float64{float64(d[0]) / length, float64(d[1]) / length, float64(d[2]) / length}
	_, _, hit := m.world.RayHit(wide(from), direction, length, m.category, nil)
	return hit
}
