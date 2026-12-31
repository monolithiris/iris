// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/contacts"
)

// fltMin is FLT_MIN, the smallest normal float32: a projection under it is the segment's start.
const fltMin float32 = 1.17549435e-38

// The blink: where a dash (the blink action STUStatescriptActionBlink) puts the body, searched as the client's mover searches it (after
// commit c6a7e5c6 internal/game/mover/blink.go; read again in the client, from base
//
//
// The client's controller of the action is filled
// by the action's evaluator: the record's nine config vars at +0x90..+0xD0 are evaluated, in order, into the controller's
// floats at +0x20..+0x40, and the override point m_overrideDstPos (+0xD8) into
// +0x50 with its flag at +0x64. On its tick the controller puts the body at the override
// point when it has one; otherwise it takes the command's direction (the right and forward bytes over 127 on the yaw's right
// and forward axes) and asks the path search where the body goes, and sets the place there (the mover's +0xB0:
// no sweep). A result at the origin moves nothing. The search, all float32 in the client's order (blinkTrace):
//
// - the direction: the command's on the ground plane, normalised; within the dead zone (cfg +8, its square compared with the
// input's) the yaw's forward, +x when even that is about zero. The side axis is up x direction; the landing's
// ring is the ground probe's (the body's ground circle rays and radius) turned from +z by the sine and cosine of 2 pi / n.
// - A, head room: a sphere of the radius less mover.blink.skin, swept from the lower sphere centre of the
// body to the upper one lifted by the configured lift (on the ground cfg +0xC, in the air cfg +0x18: the flags' 0x80000C at
//), caps how high the attempts start: max_y = min(body.y + lift, max(hit's upper centre.y, body.y)).
// - B, attempts (mover.blink.last_attempt + 1 of them, the start one radius higher each time and never above
// max_y): two sweeps of the hull of the capsule's segment and a side point (half a radius to each side, at the capsule's
// middle height; the shots' category, the map's every triangle: collision.World.CastEngine) along the distance plus a radius
// give the free fraction f; the travel f (distance + r) - r, when it is over mover.blink.travel_min and f beats the best so
// far, is walked by a temporary capsule body from the start towards its end, one round of the contact solver at a time
// most ceil(mover.blink.step_rate f) rounds; its positions are the attempt's path. The path's end along the direction over the
// distance, clamped to [0, f], is the attempt's score; the next attempt follows while the best is short of
// 1 - mover.blink.incomplete.
// - C, landing: walking the best path backwards, every radius along each of its segments, a point within
// a radius and mover.blink.skin of the straight attempt (and not that near the last one tried) is tested by rays down from
// the capsule's upper centre, at the point and around the ring, to body.y less the configured drop (cfg +0x10 on the ground,
// +0x1C in the air): the highest hit is the height, on walkable ground the hit itself, else the point's height
// (at least the hit's) back at the feet; the first that is not above max_y is where the body goes.
//
// The fourth part, the navigation fallback (: when the distance found over the divisor, cfg +4, is under the
// blink's distance and the map has navigation, the client walks the navigation's floor), is blinknav.go; it is skipped
// while the map's navigation loads and on a map without one, as the client skips it.
//
// The controller's floats at +0x14 (m_ground_ObstacleHeight) and +0x40 (m_air_ObstacleHeight) are not read by the search (reads cfg +0, +4,
// +8, +0xC or +0x18, +0x10 or +0x1C only).

// Blink is the blink action's configuration as the controller holds it.
type Blink struct {
	Distance   float64 // m_distance, cfg +0: how far
	Fallback   float64 // m_pathingPreference, cfg +4: the navigation fallback's divisor (part D, blinknav.go)
	DeadZone   float64 // m_throttleThreshold, cfg +8: the input shorter than this is "ahead"
	LiftGround float64 // m_ground_MaxRise, cfg +0xC: how high the attempts may start, on the ground
	DropGround float64 // m_ground_MaxDrop, cfg +0x10: how far below the body it may land, on the ground
	LiftAir    float64 // m_air_MaxRise, cfg +0x18: the lift in the air
	DropAir    float64 // m_air_MaxDrop, cfg +0x1C: the drop in the air
	// Override is the point the body is put at instead (m_overrideDstPos, the body's BlinkOverridePos), nil when it evaluates to none.
	Override *[3]float64
}

// blinkRules are the search's own numbers (client constants mover.blink.*).
type blinkRules struct {
	skin, minDistance, travelMin, incomplete, side  float32
	groundDivisor, navReach, navDiagonal, navSample float32
	attempts, stepRate, navWalks                    int
}

// v4 helpers: float32 lanes, each operation rounded as the SSE code rounds it.

func vAdd(a, b contacts.V3) contacts.V3 { return contacts.Add(a, b) }
func vSub(a, b contacts.V3) contacts.V3 { return contacts.Sub(a, b) }
func vMul(s float32, a contacts.V3) contacts.V3 {
	return contacts.V3{float32(s * a[0]), float32(s * a[1]), float32(s * a[2])}
}

// vDot is the shuffled sum the search's dot products take: (y + x) + z of the lane products.
func vDot(a, b contacts.V3) float32 {
	x, y, z := float32(a[0]*b[0]), float32(a[1]*b[1]), float32(a[2]*b[2])
	return float32(float32(y+x) + z)
}

func min32(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

// max32 is.
func max32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// newtonRsqrt is rsqrtps refined once: (3 - r r s) (r / 2).
func newtonRsqrt(s float32) float32 {
	r := contacts.RsqrtEstimate(s)
	return float32(float32(3-float32(float32(r*r)*s)) * float32(r*0.5))
}

// newtonRecip is rcpps refined once: 2r - r r d.
func newtonRecip(d float32) float32 {
	r := contacts.RecipEstimate(d)
	return float32(float32(r+r) - float32(float32(r*r)*d))
}

// closestOnSegment is the point of the segment a-b nearest p (the parameter by the refined reciprocal).
func closestOnSegment(a, b, p contacts.V3) contacts.V3 {
	ab := vSub(b, a)
	t0 := vDot(vSub(p, a), ab)
	if t0 < fltMin { // the start
		return a
	}
	dd := vDot(ab, ab)
	if !(t0 < dd) {
		return b
	}
	u := float32(newtonRecip(dd) * t0)
	return vAdd(vMul(u, ab), a)
}

// blinkDirection is the search's direction on the ground plane: the command's axes when they are out of the dead zone, else the
// yaw's forward, else +x.
func blinkDirection(right, forward int, axes [2]float64, deadZone float32) contacts.V3 {
	fx, fz := float32(axes[0]), float32(axes[1]) // forward (sin, 0, cos); right (-cos, 0, sin)
	rx := float32(float32(max(-127, min(127, right))) * throttleUnit)
	fw := float32(float32(max(-127, min(127, forward))) * throttleUnit)
	d := contacts.V3{float32(float32(fw*fx) + float32(rx*-fz)), 0, float32(float32(fw*fz) + float32(rx*fx))}
	if s := vDot(d, d); s >= float32(deadZone*deadZone) {
		return vMul(newtonRsqrt(s), d)
	}
	v := contacts.V3{fx, 0, fz}
	sq := float32(float32(float32(v[0]*v[0])+float32(v[1]*v[1])) + float32(v[2]*v[2]))
	if sq < flatTiny {
		return contacts.V3{1, 0, 0}
	}
	return vMul(newtonRsqrt(sq), v)
}

// pathBody is the attempt's temporary capsule: a character body of the map with the body's capsule, moved one round of
// the contact solver at a time.
type pathBody struct{ body *contacts.CharacterBody }

func (p pathBody) step(delta contacts.V3) contacts.V3 {
	return p.body.Move(delta, 0, 1, false).Position
}

// blinkTrace is where the search puts the feet; false when it moves nothing (a result at the origin).
func (m *Mover) blinkTrace(b Blink, right, forward int, axes [2]float64) ([3]float64, bool) {
	rs := m.r.blink
	body := m.engineBody()
	B := body.Position()
	S := narrow(m.Position)
	radius, segment := m.capsule(m.Crouched())
	r := float32(radius)
	p1y, p2y := r, float32(f32(segment+radius))
	p1, p2 := contacts.V3{0, p1y, 0}, contacts.V3{0, p2y, 0}
	dY := float32(S[1] - B[1])
	distance := float32(b.Distance)
	if distance < rs.minDistance {
		return wide(B), true
	}
	mid := float32(float32(p1y*0.5) + float32(p2y*0.5))
	midV := contacts.V3{0, mid, 0}
	D := blinkDirection(right, forward, axes, float32(b.DeadZone))
	side := contacts.V3{-D[2], 0, D[0]} // up x D lane by lane
	n := m.values.GroundCircleRays
	ring := make([]contacts.V3, 0, max(n, 0))
	if n > 0 {
		step := float32(twoPi / float32(n))
		sn, cs := float32(math.Sin(float64(step))), float32(math.Cos(float64(step)))
		x, z := float32(0), float32(1)
		for i := 0; i < n; i++ {
			ring = append(ring, contacts.V3{x, 0, z})
			x, z = float32(float32(z*sn)+float32(x*cs)), float32(float32(z*cs)-float32(x*sn))
		}
	}
	airborne := m.flags&m.r.inAir != 0
	lift, drop := float32(b.LiftGround), float32(b.DropGround)
	if airborne {
		lift, drop = float32(b.LiftAir), float32(b.DropAir)
	}
	m.meet(b.Distance + float64(max32(lift, drop))) // the objects of the whole search, which reaches past the tick's own (meet)
	objects := m.objectShapes(body)

	// A. Head room.
	h0 := max32(lift, 0)
	maxY := float32(h0 + B[1])
	a := vAdd(B, p1)
	top := vAdd(contacts.V3{0, h0, 0}, vAdd(B, p2))
	if hit, ok := contacts.SceneSweepOver(m.world.Engine(), objects, a, top, []contacts.V3{{}}, float32(r-rs.skin), m.category); ok {
		at := vAdd(vMul(hit.Fraction, vSub(top, a)), a)
		maxY = min32(maxY, max32(float32(at[1]-p2y), B[1]))
	}

	// B. The attempts.
	L := float32(r + distance)
	V := vMul(L, D)
	half := contacts.V3{float32(float32(r*side[0]) * rs.side), float32(float32(r*side[1]) * rs.side), float32(float32(r*side[2]) * rs.side)}
	var best float32
	incomplete := true
	var bestPath []contacts.V3
	var seg0, seg1 contacts.V3
	temp := pathBody{contacts.NewCharacterBody(r, p2y, m.world.Engine(), m.category)}
	temp.body.SetObstacles(m.objectsToMeet())
	shots := m.world.CastEngine()
	for i := 0; i < rs.attempts; i++ {
		yi := min32(maxY, float32(float32(float32(i)*r)+B[1]))
		Si := contacts.V3{B[0], yi, B[2]}
		starts := [2]contacts.V3{vAdd(half, Si), vSub(Si, half)}
		thirds := [2]contacts.V3{vAdd(half, midV), vSub(midV, half)}
		var fs [2]float32
		for h := range fs {
			fs[h] = 1
			if hit, ok := contacts.SceneSweepOver(shots, nil, starts[h], vAdd(V, starts[h]), []contacts.V3{p1, p2, thirds[h]}, 0, collision.Shots); ok {
				fs[h] = hit.Fraction
			}
		}
		f := max32(fs[0], fs[1])
		travel := max32(float32(float32(f*L)-r), 0)
		if travel > rs.travelMin && f > best {
			temp.body.Teleport(Si)
			end := vAdd(vMul(travel, D), Si)
			x := float32(float32(rs.stepRate) * f)
			steps := int(x)
			if x > float32(steps) {
				steps++
			}
			path := []contacts.V3{Si}
			cur := Si
			for k := 0; k < steps; k++ {
				gap := vSub(end, path[len(path)-1])
				if vDot(gap, gap) < float32(rs.skin*rs.skin) {
					break
				}
				cur = temp.step(vSub(end, cur))
				path = append(path, cur)
			}
			along := vDot(vSub(cur, Si), D)
			score := max32(min32(float32(along/distance), f), 0)
			if score > best {
				best, bestPath, seg0, seg1 = score, path, Si, end
				incomplete = float32(score+rs.incomplete) < 1
			}
		}
		if !(incomplete && yi < maxY) {
			break
		}
	}

	// C. The landing, walking the best path backwards.
	minY := float32(B[1] - drop)
	rr := float32(m.values.GroundCircleRadius)
	reach := float32(r + rs.skin)
	tol2 := float32(reach * reach)
	out := S
	landedWalk := false // the landing's ground was walkable (part D's divisor reads it)
	var found float32
	var last *contacts.V3
	var unit contacts.V3
	for k := len(bestPath) - 1; k >= 1 && !(found > 0); k-- {
		sg := vSub(bestPath[k], bestPath[k-1])
		s2 := float32(float32(float32(sg[1]*sg[1])+float32(sg[0]*sg[0])) + float32(sg[2]*sg[2]))
		t := float32(-1)
		if s2 >= flatTiny {
			kk := newtonRsqrt(s2)
			unit, t = vMul(kk, sg), float32(kk*s2)
		}
		for ; t >= 0 && !(found > 0); t = float32(t - r) {
			P := vAdd(vMul(t, unit), bestPath[k-1])
			pq := vSub(P, closestOnSegment(seg0, seg1, P))
			skip := vDot(pq, pq) > tol2
			if !skip && last != nil {
				pl := vSub(P, *last)
				skip = vDot(pl, pl) < tol2
			}
			if skip {
				continue
			}
			p := P
			last = &p
			bestY, walk := minY, false
			for j := -1; j < len(ring); j++ {
				C := P
				if j >= 0 {
					C = vAdd(vMul(rr, ring[j]), P)
				}
				hit, ok := m.world.Ground(float64(C[0]), float64(C[2]), float64(float32(C[1]+p2y)), float64(minY), m.category)
				if !ok {
					continue
				}
				if y := float32(hit.Y); y > bestY {
					bestY, walk = y, hit.Normal[1] > m.slopeCos32
				}
				if bestY > maxY {
					break
				}
			}
			Y := bestY
			if !walk {
				Y = float32(max32(bestY, P[1]) + dY)
			}
			if !(Y > maxY) { // a NaN lands too (the client's compare)
				out, landedWalk = contacts.V3{P[0], Y, P[2]}, walk
				dx, dz := float32(B[0]-P[0]), float32(B[2]-P[2])
				if sq := float32(float32(dx*dx) + float32(dz*dz)); sq > flatTiny {
					found = float32(sq * newtonRsqrt(sq))
				}
			}
		}
	}
	out = m.blinkFallback(blinkFound{out: out, found: found, walk: landedWalk, airborne: airborne, body: B, direction: D,
		distance: distance, fallback: float32(b.Fallback), upper: p2y})
	if sq := float32(float32(float32(out[0]*out[0])+float32(out[1]*out[1])) + float32(out[2]*out[2])); sq < flatTiny {
		return [3]float64{}, false
	}
	return wide(out), true
}

// objectShapes are the map objects (a spawn gate, a door) as the engine's shapes, for the search's sweeps.
func (m *Mover) objectShapes(body *contacts.CharacterBody) []*contacts.StaticShape {
	body.SetObstacles(m.objectsToMeet())
	defer body.SetObstacles(m.bodiesToMeet())
	return append([]*contacts.StaticShape(nil), body.Obstacles()...)
}
