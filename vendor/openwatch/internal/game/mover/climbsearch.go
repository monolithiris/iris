// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/contacts"
	"openwatch/internal/vec"
)

// climbSearch is the wall search: true when a wall holds the body this tick (the modifier's ground is the
// wall). right and forward are the shaped throttles, axes the facing.
func (m *Mover) climbSearch(frame int, dt, right, forward float64, axes [2]float64) bool {
	cfg := &m.Climb
	b := &m.climb
	m.onWall = false
	if !m.climbMaySearch() {
		return false
	}
	climbing := b.Status == climbClimbing || b.Status == climbCorner
	current := uint32(0)
	if climbing {
		current = b.Entry
	}
	vel := m.Velocity
	input, push := m.climbWish(dt, right, forward, axes)
	if climbing && since(b.StatusTick, frame) > m.r.climb.stuckAfter && vec.Length(vel) < cfg.MinSpeed {
		m.climbReset(frame)
		return false
	}
	e := cfg.entry(b.Entry)
	inputSq := input[0]*input[0] + input[1]*input[1] + input[2]*input[2]
	if e != nil && e.NeedsInput && inputSq < m.r.climb.small {
		m.climbReset(frame)
		return false
	}
	facing := [3]float64{axes[0], 0, axes[1]}
	onWall := b.Status >= climbFound && b.Status <= climbCorner
	wish := m.pushDirection(push, facing)
	horizontal := [3]float64{vel[0], 0, vel[2]}
	speedSq := vec.Dot(horizontal, horizontal)
	first := facing // where the fan begins
	if cfg.FirstAlong {
		first = wish
		if speedSq >= 1 {
			first = unitOrZero(horizontal)
		} else if onWall && cfg.TowardWall {
			first = scale3(b.Normal, -1)
		}
	}
	// The side the wall is on, worked out for every entry (: the call is made with no entry
	// or one that does not run along the wall too; it is the block's byte +0x1D). An entry that runs along the wall lets
	// go of a wall it is on once the body moves to the other side of it. MEASURED (run 20261115-061927-gw1_wallclimb, frame
	// 4074): the client's block holds side 1 after a straight climb.
	if !m.climbSide(horizontal, wish) && e != nil && e.Along && climbing && since(b.StatusTick, frame) > m.r.climb.stuckAfter {
		m.climbReset(frame)
		return false
	}
	// The held term: past the controller's first 0.3 s, with no entry, or for an entry that is not
	// held. An entry that runs along the wall then keeps its fan narrow and aimed into the wall once it is on one.
	held := since(b.StartTick, frame) > m.r.climb.sideHint || e == nil || !e.Held
	spread, fine := 1.0, false
	if onWall && held && e != nil && e.Along {
		first = scale3(b.Normal, -1)
		if (climbing || speedSq > 4) && b.Side != 0 {
			spread, fine = 0.5, true
		}
	}
	sideSign := -1.0
	if b.Side == 1 {
		sideSign = 1
	}
	rs := m.newRaySearch(frame, vel, first, climbing, onWall, e)
	rs.step *= spread
	rs.fine = fine
	turn := 1000 * sideSign // how far the wall ahead bends: this much says there is none
	if e != nil && e.CornerReach > climbFlat && onWall && b.Status != climbCorner {
		turn = m.climbCornerTurn(rs.centre, e, sideSign)
	}
	hits := m.climbRays(&rs)
	if hits.count == 0 {
		m.climbReset(frame)
		return false
	}
	avg := hits.wallNormal(b.Normal)
	if onWall {
		if towards := avg[0]*wish[0] + avg[1]*wish[1] + avg[2]*wish[2]; towards < -cfg.CosAway {
			b.AwayTick = uint32(frame)
		}
	} else if m.climbReturns(avg) {
		m.climbReset(frame)
		return false
	}
	chosen := cfg.entryFacing(facing, avg, current, onWall)
	if !m.climbTouches(&rs, avg) {
		m.climbReset(frame)
		return false
	}
	if chosen == 0 {
		m.climbReset(frame)
		return false
	}
	b.Entry = chosen
	e = cfg.entry(chosen)
	if e != nil && e.NeedsInput && inputSq < m.r.climb.small {
		m.climbReset(frame)
		return false
	}
	if !onWall && e != nil && !e.NoGate {
		if speedSq < epsilonSq { // a body that stands still attaches to nothing
			b.Entry = 0
			return false
		}
		into := [3]float64{-avg[0], 0, -avg[2]}
		if vec.Cross(facing, into)[1]*vec.Cross(horizontal, into)[1] < 0 { // it looks one way along the wall and moves the other
			m.climbReset(frame)
			return false
		}
	}
	if !onWall {
		b.Status = climbFound
		b.StatusTick = uint32(frame)
	}
	gap := 0.0
	if hits.minD2 > epsilonSq {
		gap = math.Sqrt(hits.minD2)
	}
	m.wallGap = max(0, gap-rs.reachR)
	if onWall && e != nil && e.CornerReach > climbFlat && turn*sideSign > 0 && math.Abs(turn) > e.CornerTurn {
		b.Status = climbCorner // its status tick stays: the ride's time runs on
	}
	b.Normal = avg
	m.wallNormal, m.wallPoint = avg, hits.firstPoint
	m.onWall = true
	return true
}

// climbMaySearch is whether the search runs at all: not after the climb ended, with entries, and from the ground only
// when the climb searches there.
func (m *Mover) climbMaySearch() bool {
	cfg := &m.Climb
	b := &m.climb
	if b.Status == climbEnded || len(cfg.Entries) == 0 || m.r.climb.small > cfg.MaxAngle {
		return false
	}
	return cfg.SearchGrounded || b.Status != climbSearching || m.flags&m.r.inAir != 0
}

// climbTouches is whether the body touches the wall: a sphere of the radius swept twice `near` into it.
func (m *Mover) climbTouches(rs *raySearch, wall [3]float64) bool {
	into := -(rs.nearR + rs.nearR)
	centre := rs.centre
	end := contacts.V3Of(centre[0]+into*wall[0], centre[1]+into*wall[1], centre[2]+into*wall[2])
	_, touched := contacts.SceneSweepOver(m.world.Engine(), m.obstacleShapes(), narrow(centre), end, []contacts.V3{{}}, float32(rs.reachR), m.category)
	return touched
}

// climbWish is the input in the world: (-right * side speed, 0, forward * speed) turned by the facing; and
// the push it gives in a tick: the input times the ground acceleration times dt.
func (m *Mover) climbWish(dt, right, forward float64, axes [2]float64) (input, push [3]float64) {
	d := &m.values
	speed := d.RunForward
	if forward < 0 {
		speed = d.RunBackward
	}
	lx, lz := -right*d.RunStrafe, forward*speed
	input = [3]float64{lx*axes[1] + lz*axes[0], 0, -lx*axes[0] + lz*axes[1]}
	for i := range push {
		push[i] = dt * d.AccelGround * input[i]
	}
	return input, push
}

// pushDirection is the input's direction, or the facing when there is (almost) none.
func (m *Mover) pushDirection(push, facing [3]float64) [3]float64 {
	if s := push[0]*push[0] + push[1]*push[1] + push[2]*push[2]; s >= epsilonSq {
		if k := 1 / math.Sqrt(s); k*s >= m.r.climb.small {
			return [3]float64{push[0] * k, push[1] * k, push[2] * k}
		}
	}
	return facing
}

// raySearch is the fan of rays of one wall search: where it starts, how far it reaches, and how it is spread.
type raySearch struct {
	first, centre [3]float64 // the direction of the first ray, and where they all start
	reachR        float64    // the body's radius, at least climbRadiusMin
	nearR, reach  float64
	ratio         float64 // nearR / reach
	rise          float64 // how high the jump still rises, for the second ray of a search from the air
	step          float64
	rays          int
	onWall        bool
	firstSphere   bool // the first ray is a sphere
	fine          bool // for a ride along the wall: equal steps to one hand, not to both in turn
}

// newRaySearch sets up the fan for a search at frame, from the body's centre.
func (m *Mover) newRaySearch(frame int, vel, first [3]float64, climbing, onWall bool, e *ClimbEntry) raySearch {
	cfg := &m.Climb
	b := &m.climb
	radius, _ := m.capsule(m.Crouched())
	rs := raySearch{first: first, onWall: onWall}
	rs.reachR = math.Max(m.r.climb.radiusMin, radius)
	// The body's centre the client casts from: the feet plus the mover's step height (the capsule's rest height over
	// the feet, stand_pogo / crouch_pogo), times the scale (1).
	rs.centre = [3]float64{m.Position[0], m.Position[1] + m.pogo(m.Crouched()), m.Position[2]}
	// How high the jump still rises (v^2 / 2g), for the second ray of a search from the air; mover.climb.rise otherwise
	// (UNKNOWN in the table: the search's rays run behind junk code).
	rs.rise = m.r.climb.rise
	if !climbing && vel[1] > m.r.climb.small {
		if g := m.r.gravity * m.values.GravityScale; math.Abs(g) > m.r.climb.small {
			t := vel[1] / g
			rs.rise = t * g * t * 0.5
		}
	}
	rs.rays = cfg.Rays
	if onWall {
		rs.rays /= 2
	}
	rs.step = (cfg.MaxAngle + cfg.MaxAngle) / float64(rs.rays) * 0.5
	rs.nearR = rs.reachR + cfg.ReachNear
	farR := rs.reachR + cfg.ReachFar
	rs.reach = math.Max(rs.nearR, farR)
	rs.ratio = rs.nearR / rs.reach
	// The first ray of a controller on a wall is a sphere of 0.95 of the radius under the held term (: once its
	// first 0.3 s have passed, with no entry, or at once for an entry that is not held), the others rays (the client's
	// sphere casts of radius zero). MEASURED (run 20261115-061927-gw1_wallclimb, frames 3721..3723): with a ray a straight
	// climb's second tick on the wall took the normal of the Practice Range wall's edge, (-0.31, 0, 0.95), and lost the
	// wall on the next, where the client climbed on.
	rs.firstSphere = onWall && (since(b.StartTick, frame) > m.r.climb.sideHint || e == nil || !e.Held)
	return rs
}

// rayHits is what the fan found: the hits' normals added up, the first hit's normal and point, the squared distance
// of the nearest, and how many hits were within the near reach.
type rayHits struct {
	sum, firstUnit, firstPoint [3]float64
	minD2                      float64
	count                      int
}

// climbRays casts the fan around the facing (alternately to either side, each ray further out) and gathers the walls it hits.
func (m *Mover) climbRays(rs *raySearch) rayHits {
	cfg := &m.Climb
	b := &m.climb
	scan := rs.first
	centre := rs.centre
	var h rayHits
	h.minD2 = 1e6
	for i := 0; i <= rs.rays; i++ {
		into := b.Normal[0]*scan[0] + b.Normal[1]*scan[1] + b.Normal[2]*scan[2]
		ratioI := 1.0
		if into > 0 || !rs.onWall || b.Status == climbCorner {
			ratioI = rs.ratio
		}
		castR := 0.0
		if rs.firstSphere && i == 0 && b.Status != climbCorner {
			castR = rs.reachR * m.r.climb.castShrink
		}
		if fraction, point, normal, ok := m.climbCast(centre, scan, rs.reach, castR); ok {
			if normal[1] < cfg.CosWall {
				if s := normal[0]*normal[0] + normal[2]*normal[2]; s >= epsilonSq {
					k := 1 / math.Sqrt(s)
					nu := [3]float64{normal[0] * k, 0, normal[2] * k}
					counts := true
					if !rs.onWall { // from the air the wall must also be there at the top of the jump
						high := [3]float64{centre[0], centre[1] + rs.rise, centre[2]}
						_, tri2, ok2 := m.world.RayHit(high, scan, rs.reach, m.category, nil)
						counts = ok2 && collision.TriangleNormal(tri2, scan)[1] < cfg.CosWall
					}
					if counts {
						if h.count == 0 {
							h.firstUnit, h.firstPoint = nu, point
						}
						h.sum[0], h.sum[1], h.sum[2] = h.sum[0]+nu[0], h.sum[1]+nu[1], h.sum[2]+nu[2]
						if !(fraction > ratioI) {
							h.count++
						}
						dx, dy, dz := centre[0]-point[0], centre[1]-point[1], centre[2]-point[2]
						h.minD2 = math.Min(max(0, dx*dx+dy*dy+dz*dz), h.minD2)
					}
				}
			}
		}
		if rs.fine {
			if i == 0 && h.count == 0 && b.Status != climbCorner {
				rs.step = -rs.step // nothing straight into the wall: the fan opens to the other hand
			}
			step := -rs.step
			if b.Side == 2 {
				step = rs.step
			}
			scan = turnAbout(scan, step)
			continue
		}
		sign := 1.0
		if i&1 != 0 {
			sign = -1
		}
		scan = turnAbout(scan, sign*rs.step*float64(i+1))
	}
	return h
}

// wallNormal is the wall's normal: the block's (half weight, horizontal) and the hits' averaged, normalised.
func (h *rayHits) wallNormal(block [3]float64) [3]float64 {
	count := float64(h.count) + 1
	avg := [3]float64{(block[0]*0.5 + h.sum[0]) / count, h.sum[1] / count, (block[2]*0.5 + h.sum[2]) / count}
	if s := avg[0]*avg[0] + avg[1]*avg[1] + avg[2]*avg[2]; s >= epsilonSq {
		k := 1 / math.Sqrt(s)
		return [3]float64{avg[0] * k, avg[1] * k, avg[2] * k}
	}
	return h.firstUnit
}

// entryFacing is the entry: the first whose angle holds the facing against the wall (0: none).
func (c *ClimbConfig) entryFacing(facing, wall [3]float64, current uint32, onWall bool) uint32 {
	facingIn := -(facing[0]*wall[0] + facing[1]*wall[1] + facing[2]*wall[2])
	for i := range c.Entries {
		e := &c.Entries[i]
		limit := e.CosStart
		if e.ID == current && onWall {
			limit = e.CosKeep
		}
		if facingIn > limit {
			return e.ID
		}
	}
	return 0
}

// turnAbout is the client's: the horizontal direction d turned by angle about the up axis, rebuilt as (sin,
// 0, cos) of its yaw.
func turnAbout(d [3]float64, angle float64) [3]float64 {
	yaw := 0.0
	if d[0] != 0 || d[2] != 0 {
		yaw = math.Atan2(d[0], d[2])
	}
	yaw += angle
	return [3]float64{math.Sin(yaw), 0, math.Cos(yaw)}
}

// climbCast is a cast of the search from the body's centre along scan for reach (: the mover's sweep query
// with the radius, a ray for a radius of zero, else a sphere of that radius swept through the engine's shapes).
// It returns the result's fraction of the cast (+0x30, which the query starts at 1), its point (+0x00: the sweep's contact
// on the wall, a radius beyond where a sphere's centre stopped) and the surface's normal (+0x10). The fan of
// counts a hit within
// the near reach by the fraction (hit+0x30 against the ratio of the near reach to the reach), and measures the gap the pull
// closes from the centre to the point (the nearest |centre - hit+0x00|^2, at least 0); for a ray the two agree, for the
// first cast on a wall, a sphere of 0.95 of the radius once the climb is 0.3 s old, the fraction is the centre's travel.
// MEASURED, the 2026-10-14 22:22 session (a replay of frames 15500..16000: two climbs, three double jumps): with the
// centre's stop as the point the gap fell from 0.55 m to 0.07 m on that tick (frame 15558), the pull stopped and the body
// drifted 0.25 m off the client's. After commits fb319c74 and b0b972fe.
func (m *Mover) climbCast(centre, scan [3]float64, reach, radius float64) (float64, [3]float64, [3]float64, bool) {
	if radius <= 0 {
		distance, tri, ok := m.world.RayHit(centre, scan, reach, m.category, nil)
		if !ok {
			return 0, [3]float64{}, [3]float64{}, false
		}
		point := [3]float64{centre[0] + scan[0]*distance, centre[1] + scan[1]*distance, centre[2] + scan[2]*distance}
		return distance / reach, point, collision.TriangleNormal(tri, scan), true
	}
	end := contacts.V3Of(centre[0]+scan[0]*reach, centre[1]+scan[1]*reach, centre[2]+scan[2]*reach)
	hit, ok := contacts.SceneSweepOver(m.world.Engine(), m.obstacleShapes(), narrow(centre), end, []contacts.V3{{}}, float32(radius), m.category)
	if !ok {
		return 0, [3]float64{}, [3]float64{}, false
	}
	return float64(hit.Fraction), wide(hit.Point), [3]float64{float64(hit.Normal[0]), float64(hit.Normal[1]), float64(hit.Normal[2])}, true
}
