// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
	"openwatch/internal/vec"
)

// The wall climb is the client's mover modifier of class 3 (vtable RVA 0x265A618), one controller for the climb up a wall and the
// ride along it: only the fields of its entries tell the two apart. The state STUStatescriptStateWallMove (ClimbStateClass) moves
// nothing; when it begins it hangs the modifier and configures it, once (ClimbConfig, HangWall). What the modifier does is in the
// movement state's block (world.ClimbBlock, flag 0x80), whose status is 1 while it searches, 2 when it has found a wall, 3 while
// the climb starts, 4 while it climbs, 5 at a corner, and 6 once it is over, until the body stands on the ground.
//
// The search (climbSearch) runs in every tick but status 6's. A fan of rays goes out from the body's centre, first along the facing,
// or along the velocity, the wish or the wall when the state asks for that. The surfaces in reach that are steeper than the slope
// limit count, and the average of their horizontal normals is the wall's. A sphere swept at it has to touch, and an entry has to
// take the angle between the facing and the wall. Then status 1 becomes 2 and the wall is the body's ground, on which it lands,
// jumps and crouches as in the air; otherwise the status is 1 and the usual probe looks for ground. A body that is to attach must
// also pass the side test, unless the entry leaves it out (it moves, and does not look one way along the wall and go the other),
// and with the anti-return the wall must not be the one just left. An entry along the wall keeps the side it is on, and once
// attached its fan is narrow and points at the wall. A wall that bends by more than the entry's limit, or stops, makes 2 to 5 a 5
// (climbCornerTurn).
//
// The velocity (climbVelocityPhase) is the status's. In 2 the spring pulls (climbSpring), the vertical speed is raised to
// MinUpSpeed and the mover's own step follows with attachedAccelerate, until the time of status 2 is up or the body no longer
// rises. In 3 to 5 the mover's friction, acceleration and cap run with the wall as the ground and climbDirection as forward (up, or
// along the wall to the side), the acceleration in the entry's lanes, and the spring pulls. After Duration, which a slow body uses up
// faster, comes 6 and the body falls; 6 does nothing until it lands. A controller that does not search from the ground also ends
// its ride at walkable ground in its way (climbFloor).
//
// Not here: the side of an entry that does not go along the wall (the client's block has room for it; no recording shows one, so it
// is 0), the running speed of a crouched body, the lean, and what else tells status 5 from 4
// (KNOWN-GAPS). Where the client sweeps the fan with a radius of zero this casts rays; its first cast on a wall is a
// sphere of 0.95 of the radius, as the client's (climbCast).

// ClimbStateClass is the state class whose states hang the wall controller: its vtable answers the controller's type, 3 (vtable
// 0x265A618), at +0x1b8 and configures it at +0x1c0 (0xd29ee0, which the names of the fields come from). The controller is on a body
// while a state of the class is on in any of its graphs, whatever the hero. This build has four, one each in the graphs 0x157,
// 0x10C, 0x234 and 0x263.
const ClimbStateClass = stuname.STUStatescriptStateWallMove

// ClimbEntry is one entry of a climb (STUWallMoveProfile in the state's m_profiles), as the client's configuration leaves it
// in the modifier.
type ClimbEntry struct {
	ID            uint32     // m_profileId's identifier (the low 32 bits; what the block keeps)
	Direction     [3]float64 // m_forceMovementDir, normalised: the climb's way along the wall
	LaneXZ, LaneY float64    // m_scaleHorizontalSpeed, m_scaleVerticalSpeed: the shares of the acceleration kept in the x/z and y lanes
	CosStart      float64    // cos(m_maxAngleToWallDegrees degrees): the facing within this of the wall's normal picks the entry
	CosKeep       float64    // cos(that angle + m_wallAngleHysteresisDegrees degrees): the same, for the entry in use while climbing
	FoundTime     float64    // m_preAttachTime: seconds status 2 may last while the body still rises
	StartTime     float64    // m_preAccelTime: seconds of status 3 (and the time the forward input ramps up over)
	MinUpSpeed    float64    // m_onAttachHeightBoost: the vertical speed statuses 2 and 3 lift the body to at least
	SlowRate      float64    // 1 / m_decayTimeWhenStopped (0 when that is tiny): how fast a slow climb uses up its time
	Duration      float64    // m_maxTimeOnWall: seconds of status 4
	FadeAfter     float64    // m_startGravityTime: past this, no friction and gravity fading in
	SlowAfter     float64    // m_startDecayTime: from this on (until FadeAfter) a slow climb uses up its time
	NeedsInput    bool       // m_cancelOnThrottleOff: the climb needs movement input
	NoGate        bool       // m_canEngageWhileMovingBackwards, on the owner's variables: attaching leaves the side test out
	Along         bool       // m_maintainHorizontalWallDirection: the ride goes along the wall
	Held          bool       // m_useStrongWallPull: the narrow fan and the strong spring wait until 0.3 s after the start
	CornerReach   float64    // m_externalTurnCheckRadius: climbCornerTurn's radius, 0 for no corner probe
	CornerTurn    float64    // m_externalTurnMaxAngle, radians: a wall that bends by more is a corner (status 5)
}

// ClimbConfig is the wall controller's configuration, which HangWall takes from the state's fields once, when the state begins. The
// zero value has no entries and climbs nothing.
type ClimbConfig struct {
	CosWall        float64    // cos(m_minSlopeDegrees degrees): a surface whose normal's y is under this is a wall
	ReachNear      float64    // m_findWallDistance: the reach beyond the body's radius in which a hit counts in full
	ReachFar       float64    // m_stayOnWallDistance: how far beyond the radius the rays reach
	MinSpeed       float64    // m_minSpeedToWallMove: a climb slower than this (after half a second) stops
	Rays           int        // the rays of the fan (half while on a wall)
	MaxAngle       float64    // the widest entry angle, radians: the fan's spread
	CosAway        float64    // cos(m_requiredThrottleToSurfaceAngleDegrees degrees): input this far from the wall marks the block's away tick
	SearchGrounded bool       // m_engageWhileOnGround, on the owner's variables: the search runs on the ground too
	AntiReturn     bool       // m_restrictSurfaceNormal: the wall just left is refused, by the four fields below
	FirstAlong     bool       // m_useVelocityForSearch: the fan starts along the horizontal velocity
	TowardWall     bool       // m_regularMovement: on a wall the fan starts at it
	LastNormal     [3]float64 // m_restrictedSurfaceNormal: the normal of the wall just left
	LastPos        [3]float64 // m_restrictedSurfacePosition: where the body was on it
	ReturnDist     float64    // m_restrictedSurfacePositionDistance, metres (1000 without one): a wall this near to LastPos can be the same
	ReturnAngle    float64    // m_restrictedSurfaceNormalYawToleranceDegrees, radians: a normal this near to LastNormal is the same
	Entries        []ClimbEntry
}

// ClimbEntryFields are one entry's values as the state's fields give them (an absent field is 0 or false).
type ClimbEntryFields struct {
	ID                               uint32
	Angle, ExtraAngle                float64 // m_maxAngleToWallDegrees, m_wallAngleHysteresisDegrees, degrees
	LaneY, LaneXZ                    float64 // m_scaleVerticalSpeed, m_scaleHorizontalSpeed
	Direction                        [3]float64
	NeedsInput                       bool
	FoundTime, StartTime, MinUpSpeed float64
	SlowTime, Duration               float64
	FadeAfter, SlowAfter             float64
	NoGate, Along, Held              bool
	CornerReach, CornerTurn          float64 // metres, degrees
}

// ClimbFields are a climb state's values as its fields give them.
type ClimbFields struct {
	WallAngle, ReachNear, ReachFar, MinSpeed, AwayAngle float64
	SearchGrounded                                      bool
	AntiReturn, FirstAlong, TowardWall                  bool
	LastNormal, LastPos                                 [3]float64
	ReturnDist, ReturnAngle                             float64 // metres (1000 for an absent field, from the caller), degrees
	Entries                                             []ClimbEntryFields
}

// ClimbConfigFrom is the modifier's configuration from the state's values (the client's 0xd29ee0 after its
// constructor): the angles' cosines, the entries (one without an identifier is skipped) with their direction
// normalised, and the widest entry angle.
func (m *Mover) ClimbConfigFrom(f ClimbFields) ClimbConfig {
	c := ClimbConfig{
		CosWall: math.Cos(math.Abs(f.WallAngle) * math.Pi / 180), ReachNear: f.ReachNear, ReachFar: f.ReachFar,
		MinSpeed: f.MinSpeed, Rays: 8, CosAway: math.Cos(math.Abs(f.AwayAngle) * math.Pi / 180),
		SearchGrounded: f.SearchGrounded, AntiReturn: f.AntiReturn, FirstAlong: f.FirstAlong, TowardWall: f.TowardWall,
		LastNormal: f.LastNormal, LastPos: f.LastPos, ReturnDist: f.ReturnDist, ReturnAngle: f.ReturnAngle * math.Pi / 180,
	}
	widest := 0.0
	for _, in := range f.Entries {
		if in.ID == 0 {
			continue
		}
		lower := max(0, in.ExtraAngle)
		upper := max(0, m.r.climb.angleCeiling-lower)
		angle := math.Max(math.Min(in.Angle, upper), 0)
		start := angle * math.Pi / 180
		keep := start + lower*math.Pi/180
		widest = math.Max(keep, widest)
		e := ClimbEntry{
			ID: in.ID, LaneXZ: in.LaneXZ, LaneY: in.LaneY, CosStart: math.Cos(start), CosKeep: math.Cos(keep),
			FoundTime: in.FoundTime, StartTime: in.StartTime, MinUpSpeed: in.MinUpSpeed, Duration: in.Duration,
			FadeAfter: in.FadeAfter, SlowAfter: in.SlowAfter, NeedsInput: in.NeedsInput,
			NoGate: in.NoGate, Along: in.Along, Held: in.Held, CornerReach: in.CornerReach, CornerTurn: in.CornerTurn * math.Pi / 180,
		}
		if in.SlowTime > m.r.climb.small {
			e.SlowRate = 1 / in.SlowTime
		}
		if s := in.Direction[0]*in.Direction[0] + in.Direction[1]*in.Direction[1] + in.Direction[2]*in.Direction[2]; s >= epsilonSq {
			k := 1 / math.Sqrt(s)
			e.Direction = [3]float64{in.Direction[0] * k, in.Direction[1] * k, in.Direction[2] * k}
		}
		c.Entries = append(c.Entries, e)
	}
	c.MaxAngle = widest
	return c
}

func (c *ClimbConfig) entry(id uint32) *ClimbEntry {
	for i := range c.Entries {
		if c.Entries[i].ID == id {
			return &c.Entries[i]
		}
	}
	return nil
}

// The block's statuses, and the modifier's numbers (the client's constants).
const (
	climbSearching uint8 = 1
	climbFound     uint8 = 2
	climbStarting  uint8 = 3
	climbClimbing  uint8 = 4
	climbCorner    uint8 = 5
	climbEnded     uint8 = 6

	// The modifier's numbers are the client-constants table's (mover.climb.*, rules.climb).
	climbFlag      = 0x80 // the state flag that announces the block (the fourth optional sub-structure)
	climbNoTick    = 0xFFFFFFFF
	ticksPerSecond = 62.5 // the client's clocks: (u32)(now - then) / 62.5 seconds
)

// since is the seconds from the block's tick to now (0 when now is none).
func since(then uint32, now int) float64 {
	n := uint32(now)
	if n == climbNoTick {
		return 0
	}
	return float64(n-then) / ticksPerSecond
}

// HangWall hangs the wall controller from the next step on. The key (the state's instance, its number and its activation) names what
// was read, so that a state is read once for each time it is on.
func (m *Mover) HangWall(key [3]int, config ClimbConfig) {
	m.Climbing, m.Climb = true, config
	m.wallKey, m.wallHung = key, true
}

// DropWall takes the controller away with the next step.
func (m *Mover) DropWall() {
	m.Climbing, m.Climb = false, ClimbConfig{}
	m.wallKey, m.wallHung = [3]int{}, false
}

// WallHung reports whether the state of that key hangs the controller.
func (m *Mover) WallHung(key [3]int) bool { return m.wallHung && m.wallKey == key }

// ClimbAttached reports whether the body is on a wall it climbs (the block's status 2 to 5).
func (m *Mover) ClimbAttached() bool {
	return m.flags&climbFlag != 0 && m.climb.Status >= climbFound && m.climb.Status <= climbCorner
}

// ClimbBlock is the movement state's wall climb block while the modifier is hung (nil otherwise).
func (m *Mover) ClimbBlock() *world.ClimbBlock {
	if m.flags&climbFlag == 0 {
		return nil
	}
	b := m.climb
	return &b
}

// climbBegin hangs the modifier (0xc43e40): the block is there, and searches, from this tick on.
func (m *Mover) climbBegin(frame int) {
	if m.flags&climbFlag != 0 {
		return
	}
	m.flags |= climbFlag
	m.climb = world.ClimbBlock{
		Normal: [3]float64{0, 1, 0}, Status: climbSearching, StatusTick: uint32(frame), StartTick: uint32(frame),
		AwayTick: climbNoTick,
	}
}

// climbEnd takes the modifier down (0xc43a90): the body off the ground when it was on a wall, the block gone.
func (m *Mover) climbEnd() {
	if m.flags&climbFlag == 0 {
		return
	}
	if m.ClimbAttached() {
		m.liftOff()
	}
	m.flags &^= climbFlag
	m.climb = world.ClimbBlock{}
	m.onWall = false
}

// climbOnGround is statuses 3 and 4's 0xbc0400 (0xc509ff, 0xc50115): a body that jumped or fell has those flags cleared
// and its air ticks (state +0x10) 0.
func (m *Mover) climbOnGround() {
	m.landed = false
	if m.flags&(jumpedFlag|fellFlag) != 0 {
		m.flags &^= jumpedFlag | fellFlag
		m.AirTicks = 0
	}
}

// liftOff puts the body in the air (0xbc0370).
func (m *Mover) liftOff() { m.flags |= fellFlag }

// climbReset is back to searching from this tick (0xc4fdb0); a body that was not searching leaves the ground.
func (m *Mover) climbReset(frame int) {
	if m.climb.Status != climbSearching {
		m.liftOff()
	}
	m.climb.Normal = [3]float64{0, 1, 0}
	m.climb.Entry = 0
	m.climb.Status = climbSearching
	m.climb.StatusTick = uint32(frame)
}

// climbVelocityPhase is the status's velocity phase (0xc43320). True: it took the phase (no friction, acceleration,
// cap or gravity of the mover's own this tick).
func (m *Mover) climbVelocityPhase(frame int, dt, right, forward float64) bool {
	if m.flags&climbFlag == 0 {
		return false
	}
	b := &m.climb
	if b.Status == climbEnded {
		if m.flags&m.r.inAir == 0 { // 0xc50db0: back to searching once on the ground
			m.climbReset(frame)
		}
		return false
	}
	if b.Status < climbFound || b.Status > climbCorner {
		return false
	}
	if (b.Status == climbClimbing || b.Status == climbCorner) && !(m.r.climb.small < m.values.RunForward) {
		m.climbReset(frame)
		return false
	}
	e := m.Climb.entry(b.Entry)
	if e == nil {
		m.climbReset(frame)
		return false
	}
	switch b.Status {
	case climbFound:
		return m.climbFoundPhase(frame, dt, e)
	case climbStarting:
		return m.climbStartingPhase(frame, dt, e)
	}
	return m.climbClimbingPhase(frame, dt, right, forward, e)
}

// climbLiftToMin lifts the vertical speed to the entry's minimum (0xc49710).
func (m *Mover) climbLiftToMin(e *ClimbEntry) {
	m.Velocity[1] = math.Max(e.MinUpSpeed, m.Velocity[1])
}

// climbFoundPhase is status 2 (0xc50b80): the pull, the vertical speed at least the entry's minimum; then to status 3
// unless the entry lets status 2 last while the body still rises (the default velocity phase then runs too).
func (m *Mover) climbFoundPhase(frame int, dt float64, e *ClimbEntry) bool {
	elapsed := since(m.climb.StatusTick, frame)
	m.climbSpring(frame, dt, 0, e)
	m.climbLiftToMin(e)
	if elapsed >= e.FoundTime || m.Velocity[1] < 0 {
		m.climb.Status = climbStarting
		m.climb.StatusTick = uint32(frame)
		return true
	}
	return false
}

// climbStartingPhase is status 3 (0xc508e0): on the ground, the climb's velocity with the forward input ramped over the
// entry's start time (from 0.2), the pull, the vertical minimum; status 4 once the start time is over.
func (m *Mover) climbStartingPhase(frame int, dt float64, e *ClimbEntry) bool {
	m.climbOnGround()
	elapsed := since(m.climb.StatusTick, frame)
	ramp := 1.0
	if e.StartTime > 0 {
		ramp = math.Max(min(elapsed/e.StartTime, 1), m.r.climb.rampMin)
	}
	m.climbVelocity(dt, e, ramp, true)
	m.climbSpring(frame, dt, 0, e)
	m.climbLiftToMin(e)
	if elapsed >= e.StartTime {
		m.climb.Status = climbClimbing
		m.climb.StatusTick = uint32(frame)
	}
	return true
}

// climbClimbingPhase is status 4 (0xc4ff70): on the ground; a climb slower than the forward speed uses up its time
// faster between SlowAfter and FadeAfter; past its duration the block ends (status 6, the normal back to up) and the
// body leaves the ground. Otherwise the climb's velocity (no friction past FadeAfter, and gravity fading in), the pull.
func (m *Mover) climbClimbingPhase(frame int, dt, right, forward float64, e *ClimbEntry) bool {
	b := &m.climb
	if b.Status != climbCorner {
		m.climbOnGround()
	}
	elapsed := since(b.StatusTick, frame)
	if !(elapsed > e.FadeAfter) && !(elapsed < e.SlowAfter) {
		ratio := max(min(vec.Length(m.Velocity)/m.values.RunForward, 1), 0)
		if e.NeedsInput && right*right+forward*forward < m.r.climb.small {
			ratio = 0
		}
		x := (1 - ratio) * e.SlowRate * dt
		ticks := uint32(math.Trunc(x * ticksPerSecond))
		if ticks < b.StatusTick {
			b.StatusTick -= ticks
		} else {
			b.StatusTick = 0
		}
		elapsed = since(b.StatusTick, frame)
	}
	if !(elapsed < e.Duration) {
		b.Normal = [3]float64{0, 1, 0}
		b.Entry = 0
		b.Status = climbEnded
		b.StatusTick = uint32(frame)
		m.liftOff()
		m.onWall = false
		return false
	}
	floor := 0.0
	if !m.Climb.SearchGrounded {
		var end bool
		if end, floor = m.climbFloor(); end {
			m.climbReset(frame)
			return false
		}
	}
	m.climbVelocity(dt, e, 1, !(elapsed > e.FadeAfter))
	if elapsed > e.FadeAfter && e.Duration != e.FadeAfter {
		fade := (elapsed - e.FadeAfter) / (e.Duration - e.FadeAfter)
		fade *= fade
		m.Velocity[1] += dt * -m.r.gravity * m.values.GravityScale * fade
	}
	m.climbSpring(frame, dt, floor, e)
	return true
}

// climbVelocity is the climb's velocity in the wall's frame (0xc4aa00 and the mover's own friction, acceleration and
// cap in it): the frame's normal is the wall's, its forward the entry's direction projected on the wall, the input
// (0, forward). The friction slows the velocity along the wall (on the ground only); the acceleration brings the speed
// along the forward up to the desired one by at most the ground acceleration, in the entry's lanes; the cap holds the
// speed along the wall to the direction's top speed, or to what it was before if that was more.
func (m *Mover) climbVelocity(dt float64, e *ClimbEntry, forward float64, friction bool) {
	n := m.climb.Normal
	v := m.Velocity
	vv := v[0]*n[0] + v[1]*n[1] + v[2]*n[2]
	vert := [3]float64{n[0] * vv, n[1] * vv, n[2] * vv}
	plane := [3]float64{v[0] - vert[0], v[1] - vert[1], v[2] - vert[2]}
	before := vec.Length(plane)
	fw := m.climbDirection(e, n, v)
	grounded := m.flags&m.r.inAir == 0
	if friction && grounded {
		m.climbFriction(dt, plane, before)
	}
	if fw[0]*fw[0]+fw[1]*fw[1]+fw[2]*fw[2] >= epsilonSq {
		m.climbAccelerate(dt, e, forward, fw, vert, grounded)
	}
	m.climbCap(fw, before)
}

// alongWall is the entry's direction along the wall: projected on it and normalised (zero when it points into it).
func alongWall(direction, n [3]float64) [3]float64 {
	nd := n[0]*direction[0] + n[1]*direction[1] + n[2]*direction[2]
	fw := [3]float64{direction[0] - n[0]*nd, direction[1] - n[1]*nd, direction[2] - n[2]*nd}
	if s := fw[0]*fw[0] + fw[1]*fw[1] + fw[2]*fw[2]; s >= epsilonSq {
		k := 1 / math.Sqrt(s)
		return [3]float64{fw[0] * k, fw[1] * k, fw[2] * k}
	}
	return [3]float64{}
}

// climbFriction slows the velocity along the wall (plane, of speed before the tick's changes).
func (m *Mover) climbFriction(dt float64, plane [3]float64, speed float64) {
	d := &m.values
	rate := d.DecelGroundBase*d.RunForward + max(0, speed-d.DecelGroundBaseSpeed)*d.DecelGroundPerSpeed*m.base.RunForward
	slow := math.Min(speed, dt*rate)
	if speed*speed > epsilonSq && slow > 0 {
		for i := range m.Velocity {
			m.Velocity[i] -= plane[i] / speed * slow
		}
	}
}

// climbAccelerate brings the speed along the forward fw up to the desired one by at most the acceleration, in the
// entry's lanes. vert is the velocity's part along the wall's normal.
func (m *Mover) climbAccelerate(dt float64, e *ClimbEntry, forward float64, fw, vert [3]float64, grounded bool) {
	d := &m.values
	want := forward * d.RunForward // the desired speed along the forward: the input (0, forward) at the forward speed
	if forward < 0 {
		want = -forward * d.RunBackward
	}
	accel := d.AccelGround
	if !grounded {
		accel = d.AccelAir
		if m.flags&touchingFlag != 0 {
			accel = d.AccelAirTouching
		}
	}
	accel *= d.RunForward
	v := m.Velocity
	along := (v[0]-vert[0])*fw[0] + (v[1]-vert[1])*fw[1] + (v[2]-vert[2])*fw[2]
	if left := want - along; left > 0 {
		k := math.Min(accel*dt, left)
		lanes := [3]float64{e.LaneXZ, e.LaneY, e.LaneXZ}
		for i := range m.Velocity {
			m.Velocity[i] += fw[i] * k * lanes[i]
		}
	}
}

// climbCap is the mover's cap in the climb's frame (CODE 0xc34090 with the frame of 0xc4aa00): the velocity is split
// along the mover's up (+176 of the mover, the world's up), not the wall's normal, so it is the horizontal speed that is
// held, to the top speed in its direction against the frame's forward (0xbbef40: strafe, blended toward the forward
// speed by the cosine to fw, toward the backward speed when it points away) or to the speed along the wall before this
// tick (the frame's +48, before) if that was more; the vertical speed is kept. A body that reaches a wall fast across
// it keeps that speed into the climb's first tick (the 2026-10-14 22:22 session's 17730: the cap along the wall had
// taken 1.9 m/s off its horizontal speed and 0.4 m/s off its vertical one). After LeSqueed's vm-casc-parser commit
// b0b972fe.
func (m *Mover) climbCap(fw [3]float64, before float64) {
	vx, vy, vz := f32(m.Velocity[0]), m.Velocity[1], f32(m.Velocity[2])
	squared := squares(vx, 0, vz)
	speed := exactLength(squared)
	limit := m.capOf(vx, vz, speed, [2]float64{fw[0], fw[2]})
	allowed := math.Min(speed, math.Max(limit, before))
	if math.Abs(speed-allowed) > m.r.landLimit && squared >= epsilonSq {
		k := inverseLength(squared)
		m.Velocity = [3]float64{f32(f32(vx*k) * allowed), vy, f32(f32(vz*k) * allowed)}
	}
}
