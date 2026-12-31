// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/clientmath"
	"openwatch/internal/vec"
)

// What the wall controller has for a ride along a wall: the side, the probe of the corner ahead, the refusal of the wall just
// left, the floor check, the spring and the direction. Each works only when its field of ClimbConfig or of the entry is set, and an
// entry that goes straight up sets none.
//
// After upstream's mover of its own for the same client code (commit 0edd3d2, internal/game/mover/wallride.go: wallSide,
// wallCorner, wallAsin, the anti-return part of wallSearch, wallFloor, wallSpring, wallAccelerate and the direction part of
// wallRun), which the addresses here come from.

const (
	climbFlat       = 1.1920929e-05 // a normal's length or a cosine under this counts as none
	climbCornerStep = 1.134464      // the corner probe's chord, 65 degrees
	climbSideAlong  = 0.93970001    // cos 20 degrees: moving this straight at the wall keeps the side
	climbSpringHeld = 540.0         // the spring's rate for a held entry 0.3 s after the start
	climbAwayKept   = 0.30000001    // what a frame leaves of a held entry's speed toward the wall
	climbFloorDepth = 2.0           // how far under the feet the floor check looks, metres
	climbFloorLift  = 0.5           // the floor factor's fall per metre of depth (client routine, 0xc506a3)
	climbLiftRate   = 30.0          // the held ride's lift toward the minimum vertical speed (client routine, 0xc4fc51)
)

// climbAsin is the client's arcsine client routine (clientmath.AsinPoly): the anti-return's "within 10 degrees" holds up to 11.94
// degrees apart.
func climbAsin(x float64) float64 { return float64(clientmath.AsinPoly(float32(x))) }

func scale3(a [3]float64, k float64) [3]float64 { return [3]float64{a[0] * k, a[1] * k, a[2] * k} }

func add3(a, b [3]float64) [3]float64 { return [3]float64{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

// unitOrZero is a direction made unit, zero for one with no length (the client's pattern around rsqrt).
func unitOrZero(a [3]float64) [3]float64 {
	n := vec.Dot(a, a)
	if n < epsilonSq {
		return [3]float64{}
	}
	return scale3(a, 1/math.Sqrt(n))
}

// rotateY turns a direction about up by angle (yaw = atan2(x, z)).
func rotateY(v [3]float64, angle float64) [3]float64 {
	s, c := math.Sin(angle), math.Cos(angle)
	return [3]float64{v[0]*c + v[2]*s, v[1], -v[0]*s + v[2]*c}
}

// yawOf is a direction's yaw, 0 for one that is straight up or down.
func yawOf(v [3]float64) float64 {
	if v[0] == 0 && v[2] == 0 {
		return 0
	}
	return math.Atan2(v[0], v[2])
}

// wrapAngle is client routine.
func wrapAngle(a float64) float64 {
	if a > 9.424778 || a < -9.424778 {
		a = math.Mod(a, 2*math.Pi)
	}
	if a > math.Pi {
		return a - 2*math.Pi
	}
	if a < -math.Pi {
		return a + 2*math.Pi
	}
	return a
}

// climbHit is what a cast met: the share of the way it got, the point and the surface's normal.
type climbHit struct {
	fraction float64
	point    [3]float64
	normal   [3]float64
}

// climbCastTo casts a sphere, a ray for a radius of 0, from start to end through the world (0xc47730); nil when it meets nothing.
func (m *Mover) climbCastTo(start, end [3]float64, radius float64) *climbHit {
	way := vec.Sub(end, start)
	length := vec.Length(way)
	if length < climbFlat || m.world == nil {
		return nil
	}
	dir := scale3(way, 1/length)
	fraction, point, normal, ok := m.climbCast(start, dir, length, radius)
	if !ok {
		return nil
	}
	return &climbHit{fraction: fraction, point: point, normal: normal}
}

// climbSide works out which side the wall is on (0xc4af30) from the way the body moves, or wants to while it is slow. It reports
// whether that agrees with the side the block has. A slow body that is not riding yet and does not go straight at the wall may
// change the side; every other body keeps it.
func (m *Mover) climbSide(horizontal, wish [3]float64) bool {
	b := &m.climb
	if b.Status < climbFound || b.Status > climbCorner {
		return true
	}
	direction, fast := wish, false
	if vec.Dot(horizontal, horizontal) >= 4 {
		direction, fast = unitOrZero(horizontal), true
	}
	toWall := unitOrZero(scale3(b.Normal, -1))
	if direction == ([3]float64{}) || toWall == ([3]float64{}) {
		return true
	}
	side := uint8(1)
	if vec.Cross(toWall, direction)[1] > 0 {
		side = 2
	}
	if b.Side != 0 && (fast || b.Status > climbStarting || vec.Dot(direction, toWall) >= climbSideAlong) {
		return side == b.Side
	}
	b.Side = side
	return true
}

// climbCornerTurn is how far the wall bends around the body, positive for side 1. It walks along chords of 65 degrees on a circle
// of radius CornerReach whose centre lies as deep in the wall, once forward and once backward, each to the first surface it meets,
// and adds up how far the two surfaces' yaws are off the wall's own. With no surface forward it is 1000 with the sign of sideSign.
// A body at a corner already (status 5) is not asked about.
func (m *Mover) climbCornerTurn(origin [3]float64, e *ClimbEntry, sideSign float64) float64 {
	b := &m.climb
	n := b.Normal
	centre := vec.Sub(origin, scale3(n, e.CornerReach))
	rel := vec.Sub(origin, centre)
	length := vec.Length(rel)
	var u [3]float64
	if length*length >= epsilonSq {
		u = scale3(rel, 1/length)
	} else {
		length = -1
	}
	probe := func(turn float64) ([3]float64, float64, bool) {
		p, swept := u, 0.0
		for left := 2 * math.Pi; ; {
			q := rotateY(p, turn)
			left -= climbCornerStep
			swept += climbCornerStep
			if hit := m.climbCastTo(add3(scale3(p, length), centre), add3(scale3(q, length), centre), 0); hit != nil {
				return unitOrZero(hit.normal), swept, true
			}
			p = q
			if left <= 0 {
				return [3]float64{}, swept, false
			}
		}
	}
	step := climbCornerStep
	if b.Side == 2 {
		step = -step
	}
	ahead, sweptAhead, met := probe(step)
	behind, sweptBehind, metBehind := probe(-step)
	if !metBehind {
		behind = n
	}
	if !met {
		return 1000 * sideSign
	}
	wall := yawOf(n)
	d1 := wrapAngle(yawOf(ahead) - wall)
	d2 := wrapAngle(wall - yawOf(behind))
	// a bend of more than half a turn wraps to the other sign: the angle walked tells it from a bend the other way
	if d1*sideSign < 0 && math.Abs(d1) > math.Pi/2 && sweptAhead > math.Pi/2 {
		d1 += sideSign * 2 * math.Pi
	}
	if d2*sideSign < 0 && math.Abs(d2) > math.Pi/2 && sweptBehind > math.Pi/2 {
		d2 += sideSign * 2 * math.Pi
	}
	if d2*sideSign > 0 {
		d2 = 0
	}
	return d1 + d2
}

// climbReturns reports whether a wall found before the body attaches is the one it left: its normal within ReturnAngle of the last
// one's horizontal part, and the body within ReturnDist of where it was then. False without the anti-return or a last wall.
func (m *Mover) climbReturns(normal [3]float64) bool {
	cfg := &m.Climb
	flat := [3]float64{cfg.LastNormal[0], 0, cfg.LastNormal[2]}
	if !cfg.AntiReturn || vec.Dot(cfg.LastNormal, cfg.LastNormal) < epsilonSq || vec.Dot(flat, flat) < epsilonSq {
		return false
	}
	cosine := f32(vec.Dot(unitOrZero(flat), unitOrZero(normal)))
	angle := f32(f32(math.Pi/2) - climbAsin(cosine))
	if !(angle < cfg.ReturnAngle) { // so written, a NaN is no return
		return false
	}
	away := vec.Sub(m.Position, cfg.LastPos)
	return vec.Dot(away, away) < f32(cfg.ReturnDist*cfg.ReturnDist)
}

// climbFloor is the floor check of statuses 4 and 5 for a controller that does not search from the ground (0xc4ff70 at
// 0xc506a3): a ray from the search's origin plus the stand radius down to 2 m under the feet; walkable ground met at or
// above the feet while moving into it ends the ride. Walkable ground under the feet gives the spring's floor factor,
// 1 - depth/2 (0 without such ground).
func (m *Mover) climbFloor() (end bool, factor float64) {
	origin := [3]float64{m.Position[0], f32(m.Position[1] + f32(m.data.StandPogo)), m.Position[2]}
	top := add3(origin, [3]float64{0, math.Max(m.r.climb.radiusMin, f32(m.data.StandRadius)), 0})
	bottom := [3]float64{m.Position[0], m.Position[1] - climbFloorDepth, m.Position[2]}
	hit := m.climbCastTo(top, bottom, 0)
	if hit == nil || hit.normal[1] <= m.slopeCos {
		return false, 0
	}
	if hit.point[1] < m.Position[1] {
		return false, max(min(f32(1-f32(f32(m.Position[1]-hit.point[1])*climbFloorLift)), 1), 0)
	}
	return vec.Dot(m.Velocity, hit.normal) < 0, 0
}

// climbSpring pulls the body to its wall (0xc4fa10): the velocity changes by the gap times 35 times dt, against the normal. From
// 0.3 s after the start a held entry also takes away most of the speed toward the wall, and its 35 becomes
// 540; a body moving away from the wall is pulled less the more it moves away, and in status 5 not at all. Outside status
// 5 a held entry also lifts a vertical speed under its minimum by (min - vy) * floor * 30 * dt (0xc4fc51); floor is status
// 4's floor factor (climbFloor), 0 from statuses 2 and 3 (0xc50cd9, 0xc50b36).
func (m *Mover) climbSpring(frame int, dt, floor float64, e *ClimbEntry) {
	b := &m.climb
	n, v := b.Normal, m.Velocity
	k := m.r.climb.pullRate
	if e != nil && e.Held {
		away := vec.Dot(n, unitOrZero([3]float64{v[0], 0, v[2]})) // above 0: it moves off the wall
		if b.Status == climbCorner {
			if away > climbFlat {
				return
			}
		} else {
			if m.ClimbAttached() && since(b.StartTick, frame) > m.r.climb.sideHint {
				k = climbSpringHeld
				kept := climbAwayKept
				if dt != 1/ticksPerSecond {
					kept = math.Exp(math.Log(0.3) * ticksPerSecond * dt)
				}
				into := v[0]*n[0] + v[2]*n[2]
				v[0] -= n[0] * into * (1 - kept)
				v[2] -= n[2] * into * (1 - kept)
			}
			if away <= climbFlat {
				k *= 1 - math.Abs(away)
			}
			if floor > climbFlat && m.Velocity[1] < e.MinUpSpeed {
				v[1] += (e.MinUpSpeed - m.Velocity[1]) * f32(floor*climbLiftRate) * dt
			}
		}
	}
	m.Velocity = vec.Sub(v, scale3(n, m.wallGap*k*dt))
}

// climbDirection is the way a ride goes along the wall, of length 1, or 0 for one that points into it (0xc4aa00): the entry's
// direction, or the velocity in the entry's lanes when it names none, laid on the wall; for a ride to a known side the wall's own
// horizontal direction to that side.
func (m *Mover) climbDirection(e *ClimbEntry, n, v [3]float64) [3]float64 {
	if side := m.climb.Side; e.Along && side != 0 && m.onWall {
		up := [3]float64{0, 1, 0}
		if side == 2 {
			return unitOrZero(vec.Cross(n, up))
		}
		return unitOrZero(vec.Cross(up, n))
	}
	direction := e.Direction
	if math.Abs(vec.Dot(direction, direction)-1) >= 0.0080000004 {
		direction = unitOrZero([3]float64{v[0] * e.LaneXZ, v[1] * e.LaneY, v[2] * e.LaneXZ})
	}
	return alongWall(direction, n)
}

// attachedAccelerate is the acceleration of a body in status 2 (0xc334a0, its branch for an attached body): horizontal, up to the
// wished speed in the wished direction.
func (m *Mover) attachedAccelerate(dt, right, forward float64, axes [2]float64) {
	d := m.values
	wx, wz, wish := m.wish(right, forward, axes)
	if wish <= 0 {
		return
	}
	rate := d.AccelGround
	if m.flags&m.r.inAir != 0 {
		rate = d.AccelAir
		if m.flags&touchingFlag != 0 {
			rate = d.AccelAirTouching
		}
	}
	along := m.Velocity[0]*wx + m.Velocity[2]*wz
	if wish-along > 0 {
		gain := math.Min(rate*d.RunForward*dt, wish-along)
		m.Velocity[0] += wx * gain
		m.Velocity[2] += wz * gain
	}
}
