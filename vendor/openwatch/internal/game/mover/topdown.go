// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/barred"
	"openwatch/internal/game/stu/stuname"
)

const topDownName = "top-down"

// TopDownStateClass is the top-down view state (the roles' modifier.steer_toward / mover_controller.steer_toward): Doomfist's
// Meteor Strike (graph 0xC51 n70) holds it while the body is up.
const TopDownStateClass = stuname.STUStatescriptStateMoveAsColumn

// topDown is the client's mover modifier class 13, hung while a STUStatescriptStateMoveAsColumn state is on: the class's begin (shared
// with the mover-modifier family) hangs it and its end takes it off; its kind getter answers 13,
// its "always ticks" getter true; the factory case 13 builds, whose activation
// and deactivation are empty. PROVEN phases, each taking the mover's own:
// - phase 1: the ground record reset (+0x34 = 0, +0x20/+0x28 the constants /
// , +0x30, +0x10..+0x1C, +0x38 = 1: no ground), the flags word (+0xD40) loses 0x20000
// (touchingFlag), the body leaves any parent frame; no probe, no landing, fall, jump or crouch and no
// air-tick count;
// - phase 3 in place of the ground snap and spring: the spring offset (+0xD6C, state +44) becomes
// - and its speed (+0xD7C, state +60) 0, both
// on the 1/1024 grid.
//
// The velocity phase is the mover's own (no +0x58), so gravity acts in the air. The before-move step
// returns 1 and the move then places the body at the step's output instead of sweeping it (topDownStep).
// NOT MODELLED (cited gaps): the zero move behind the mover's byte +0x14E0, the obstacle list 's
// entries added to the cast filter, and what
// does to the velocity after the placement (the velocity is kept).
type topDown struct {
	TopDownFields
	areas  barred.Areas // the map's damage areas for the step's query; nil: none
	height float64      // the map record's height under which the query bars every point (barred.Height when the map gives none)
	frame  int          // the step's third argument (r8d, [rsp+0x30]): its level phase is that mod 5; the command frame
}

// TopDownFields are the modifier's three fields as the state's configure writes them from the node: the
// byte +0x18 from m_useLowestResultInsteadOfHighest, the float +0x1C from m_maxColumnHeight (+0xF0, 0 when
// absent:) and the float +0x20 from m_minimumYValue. The step
// writes +0x20 back (the floor it has seen).
type TopDownFields struct {
	Below  bool    // +0x18: the levels run upward from the floor and the final cast drops onto it
	Height float64 // +0x1C: how far the step looks below the body's middle
	Floor  float64 // +0x20: the floor height kept across ticks
}

// TopDownNoFloor is +0x20's value when the node gives none.
const TopDownNoFloor = -100000.0

const (
	topDownDrop    = 50.0  // the ground ray's length below the body's middle
	topDownCeiling = 1.0   // added to +0x1C
	topDownSkin    = 0.015 // the casts' radius is the capsule's less this
	topDownPhases  = 5     // the levels after the first run on one tick in five
	topDownRounds  = 3     // the level move's rounds
	topDownReach   = 0.707 // the share of the step a level's move must make to end the search
	topDownClose   = 0.004 // or come within this of it
)

func (*topDown) Name() string { return topDownName }

// StartTopDown hangs class 13 with the node's fields; it lasts until EndTopDown.
func (m *Mover) StartTopDown(f TopDownFields) {
	if !m.TopDown() {
		m.give(&topDown{TopDownFields: f, height: barred.Height})
	}
}

// ConfigureTopDown writes the node's fields to class 13 again when its variables have changed them (the configure writes
// all three, so the floor kept across ticks starts again). Meteor Strike's n70 takes two of them from #10906, which its graph
// writes while the state is on.
func (m *Mover) ConfigureTopDown(f TopDownFields) {
	if td := m.topDownOn(); td != nil && (td.Below != f.Below || td.Height != f.Height) {
		td.TopDownFields = f
	}
}

// UseDamageAreas gives class 13 the map's damage areas (the highest point at which a segment enters one the query
// counts) and the map record's height under which the query bars every point (barred.Height for a map that gives none).
func (m *Mover) UseDamageAreas(entry barred.Areas, height float64) {
	if td := m.topDownOn(); td != nil {
		td.areas, td.height = entry, height
	}
}

// EndTopDown takes class 13 off (its deactivation writes nothing).
func (m *Mover) EndTopDown() {
	if m.TopDown() {
		m.take(topDownName)
	}
}

func (m *Mover) topDownOn() *topDown {
	if td, ok := m.Ability(topDownName).(*topDown); ok {
		return td
	}
	return nil
}

// TopDown reports whether class 13 is on.
func (m *Mover) TopDown() bool { return m.Ability(topDownName) != nil }

// topDownGround is phase 1: no ground, the touching flag off, out of the parent frame (carrier velocity kept as
// hands it over, flightGround). The tick finds no ground and counts no air tick.
func (m *Mover) topDownGround(s *tickState) {
	if td := m.topDownOn(); td != nil {
		td.frame = s.frame
	}
	s.hasGround = false
	s.ground.Normal = [3]float64{0, 1, 0}
	m.metFound = false
	m.flags &^= touchingFlag
	if m.parent != 0 {
		m.Velocity = add32(m.Velocity, m.carrierVelocity)
		m.parent, m.parentSub = 0, 0
	}
}

// topDownSpring is phase 3: the spring offset -pogo, its speed 0, on the 1/1024 grid. The steps the
// record carries follow the offset (springGrid); the offset itself keeps the phase's value.
func (m *Mover) topDownSpring() {
	spring := quantise(f32(-f32(m.pogoNow())))
	m.spring = spring
	m.springGrid()
	m.spring = spring
	m.springSpeed = 0
}

// topDownCast is the step's cast: the mover's sweep query from a to b with the radius (a ray for 0) over
// the world and the other bodies (climbCast); its fraction starts at 1 (+0x30 = out+0x60 in the step).
func (m *Mover) topDownCast(a, b [3]float64, radius float64) (float64, bool) {
	d := [3]float64{b[0] - a[0], b[1] - a[1], b[2] - a[2]}
	length := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
	if length*length <= epsilonSq {
		return 1, false
	}
	frac, _, _, ok := m.climbCast(a, [3]float64{d[0] / length, d[1] / length, d[2] / length}, length, radius)
	if !ok || frac > 1 {
		return 1, false
	}
	return frac, true
}

// topDownStep is the before-move step of class 13: where the body goes this tick (the body's position, the capsule's
// base). From the capsule at P:
// - what bars the way below: from P + H/2 down 50 m, shortened by the ground: true when the
// way is barred (barred.Query), the point where it is; else -100000, plain ground counts for nothing; above +0x20 it becomes
// +0x20;
// - the floor: a cast (radius R - 0.015) from the middle T = P + H/2 down +0x1C + 1, its stop less the radius,
// no higher than P, and when under +0x20 min(T.y, +0x20);
// - the ceiling: a cast up from T by +0x1C - (P.y - floor), its stop plus the radius, at least P.y + H; under
// +0x20 sets +0x20 = ceiling - H; the floor becomes max(floor, +0x20);
// - the levels: n = 1, or floor((|ceiling - floor| - H) / R) + 1 when the span passes H, each R above
// the floor at T's x/z; with +0x18 upward from 0, else downward from n-1; after the first only those whose index mod 5 is
// the frame's and whose ray (radius 0) from the level's middle along the velocity's direction for
// H/2 is clear. No flat velocity (x^2+z^2 under 1.18e-36): the level is the answer (
// ). Else the body is put there and moved by v*dt; an end not below the ground
// whose progress along v beats the best is the best, and the search ends once that progress is
// within 0.004 of 0.707|v dt| or past it;
// - the final cast from the best raised by R (with +0x18) or H - R toward its x/z at max(T.y - (+0x1C + 1) with
// +0x18, else ceiling + 1; +0x20): with +0x18 the stop less the radius lowers the best, else the stop less H - radius
// raises it.
func (m *Mover) topDownStep(td *topDown, dt float64) [3]float64 {
	body := m.engineBody()
	p := wide(body.Position())
	radius := float64(body.Radius())
	seg := math.Abs(float64(body.Top()) - radius) // |B - A|: the capsule stands upright
	if seg*seg <= epsilonSq {
		seg = 0
	}
	h := f32(f32(radius*2) + seg)
	half := f32(h * 0.5)
	// The casts reach +0x1C + 1 below the middle and as far above it, past the tick's own objects (meet): a moving platform
	// under the column is in the client's casts (dm3 z1, Volskaya, 2026-11-26: the client's floor on platform 0x80000534 as it
	// passed under the column put the body 2.53 m above the server's for the 60 frames of the pass).
	if m.meet(td.Height + topDownCeiling + h) {
		body.SetObstacles(m.bodiesToMeet())
	}
	ground := TopDownNoFloor
	top := [3]float64{p[0], f32(p[1] + half), p[2]}
	cast := func(from, to [3]float64) ([3]float64, bool) {
		dist, _, ok := m.world.RayHit(from, [3]float64{0, -1, 0}, from[1]-to[1], barred.Category, nil)
		return [3]float64{from[0], f32(from[1] - dist), from[2]}, ok
	}
	if at, ok := barred.Query(td.height, td.areas, cast, top, [3]float64{top[0], f32(top[1] - topDownDrop), top[2]}); ok {
		ground = f32(at[1])
	}
	if ground > td.Floor {
		td.Floor = ground
	}
	r := f32(radius - topDownSkin)
	down := [3]float64{top[0], f32(top[1] - f32(td.Height+topDownCeiling)), top[2]}
	floor := down[1]
	if frac, ok := m.topDownCast(top, down, r); ok {
		floor = f32(f32(top[1]+(down[1]-top[1])*frac) - r)
	}
	if floor > p[1] {
		floor = p[1]
	}
	if floor < td.Floor {
		floor = math.Min(top[1], td.Floor)
	}
	up := [3]float64{top[0], f32(top[1] + f32(td.Height-f32(p[1]-floor))), top[2]}
	ceiling := up[1]
	if frac, ok := m.topDownCast(top, up, r); ok {
		ceiling = f32(r + f32(top[1]+(up[1]-top[1])*frac))
	}
	if least := f32(p[1] + h); ceiling < least {
		ceiling = least
	}
	if ceiling < td.Floor {
		td.Floor = f32(ceiling - h)
	}
	floor = math.Max(floor, td.Floor)
	n := 1
	if span := math.Abs(ceiling - floor); span > h {
		n = int(math.Floor(f32((span-h)/radius))) + 1
	}
	first, stop, step := n-1, -1, -1
	if td.Below {
		first, stop, step = 0, n, 1
	}
	phase := td.frame % topDownPhases
	best, bestProgress := p, -math.MaxFloat32
	v := m.Velocity
	for level := first; level != stop; level += step {
		if level != first && level%topDownPhases != phase {
			continue
		}
		pos := [3]float64{top[0], f32(floor + radius*float64(level)), top[2]}
		if v[0]*v[0]+v[2]*v[2] < epsilonSq {
			best = pos
			break
		}
		speed := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
		dir := [3]float64{v[0] / speed, v[1] / speed, v[2] / speed}
		raised := [3]float64{pos[0], f32(pos[1] + half), pos[2]}
		if level != first {
			ahead := [3]float64{raised[0] + dir[0]*half, raised[1] + dir[1]*half, raised[2] + dir[2]*half}
			if _, hit := m.topDownCast(raised, ahead, 0); hit {
				continue
			}
		}
		body.Teleport(narrow(pos))
		shift := [3]float64{f32(v[0] * dt), f32(v[1] * dt), f32(v[2] * dt)}
		end := wide(body.Move(narrow(shift), dt, topDownRounds, false).Position)
		if end[1] < ground {
			continue
		}
		length := math.Sqrt(shift[0]*shift[0] + shift[1]*shift[1] + shift[2]*shift[2])
		progress := ((end[0]-pos[0])*shift[0] + (end[1]-pos[1])*shift[1] + (end[2]-pos[2])*shift[2]) / length
		if progress <= bestProgress {
			continue
		}
		best, bestProgress = end, progress
		full := length * topDownReach
		if math.Abs(progress-full) <= topDownClose || progress > full {
			break
		}
	}
	endY := math.Max(f32(ceiling+topDownCeiling), td.Floor)
	lift := f32(h - radius)
	if td.Below {
		endY = math.Max(f32(top[1]-f32(td.Height+topDownCeiling)), td.Floor)
		lift = radius
	}
	start := [3]float64{best[0], f32(best[1] + lift), best[2]}
	end := [3]float64{best[0], endY, best[2]}
	if frac, ok := m.topDownCast(start, end, r); ok {
		y := f32(start[1] + (end[1]-start[1])*frac)
		if td.Below {
			if y = f32(y - r); y < best[1] {
				best[1] = y
			}
		} else if y = f32(y - f32(h-r)); y > best[1] {
			best[1] = y
		}
	}
	body.Teleport(narrow(p))
	return best
}
