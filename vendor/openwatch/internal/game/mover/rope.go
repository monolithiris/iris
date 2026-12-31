// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/contacts"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/world"
)

// The rope, as the client's mover modifier class 14 runs it (after commit c6a7e5c6
// internal/game/mover/rope.go; read again in the client). The state that hangs it is RopeStateClass (the role
// mover_controller.ai_mover): the client's node class answers class 14 and its configure
// writes the modifier from the node's fields by the schema's offsets:
// +0x20 the anchor in the world and +0x30 the point kept, +0x70 the entity
// , +0x74 the bone, +0x50 the offset (m_sourceOffset,
// +0x120), +0x78 the start length, +0x80 the break time (m_stuckTimeout, +0x160;
//), +0x84 and +0x88 the length's range, +0x8C the reel
// , +0x90 the rate and +0x94 the lift speed (m_minimumUpSpeedToFall,
// +0x150). The modifier: the activation (flag mover.flags.rope
// and the block at state +0xC0: held, the start length, no frames, the rate), the deactivation (the flag and the
// status go). Its steps:
// - the velocity phase takes the mover's while the flag is set, in a context whose up, in the air,
// is the rope's direction from the attach point to the anchor (ropeFrame, ropeVelocityPhase; groundRopeUp on the ground);
// - before the move the reel (ropeReel);
// - after the move the hold, which always asks for the second move (ropeAfterMove, secondMove);
// - after that the count of the frames past the length plus mover.rope.slack (ropeCount).
// The match evaluates the fields every tick; the anchor is placed again only when the point or the entity changed (placeAnchor). Sent: Snapshot.Rope (RopeRecord) goes as the record's second optional sub-structure with
// world.RopeFlag, as the owner's client predicts the flag while the rope is hung.

// RopeStateClass is the class of the state that hangs the rope on the body's mover while it is on (the role
// mover_controller.ai_mover of data/statescript_roles_174.json).
const RopeStateClass = stuname.STUStatescriptStateTether

// RopeConfig is the rope's configuration from the state's fields, as the configure leaves it in the modifier.
type RopeConfig struct {
	Point       [3]float64 // m_destinationPos: the anchor in the world, or in Entity's space when it names one (+0x20, +0x30)
	Offset      [3]float64 // m_sourceOffset: the attach point from the feet in the body's frame (+0x50)
	Entity      uint32     // m_destinationEntity: the entity the anchor is on (0: none, the point is the anchor; +0x70)
	StartLength float64    // m_distance: the length the activation gives the rope (+0x78)
	BreakTime   float64    // m_stuckTimeout: seconds past the length that break the rope (+0x80)
	MinLength   float64    // m_autoRetractMin (+0x84)
	MaxLength   float64    // m_autoRetractMax (+0x88)
	Reel        bool       // m_autoRetract: the length follows the distance and the rate (+0x8C)
	Rate        float64    // m_lineSpeed: m/s the length grows by (+0x90)
	LiftSpeed   float64    // m_minimumUpSpeedToFall: an upward correction faster than this (m/s) lifts the body off the ground (+0x94)
}

// RopeBlock is the movement state's rope block (+0xC0) while the rope is hung.
type RopeBlock struct {
	Status int     // +0: 1 held, 2 broken
	Length float64 // +4
	Frames int     // +8: the frames the attach point has been past the length plus the slack
	Rate   float64 // +12: the rate the last reel took
}

// The statuses of a rope.
const (
	ropeHeld   = 1
	ropeBroken = 2
)

// ropeRules are the rope's numbers: the break time under which it never breaks and the slack of the counter.
type ropeRules struct{ breakMin, slack float64 }

// ropeEntry is one rope of the client's list of modifiers (mover +0x500, 0x30-byte entries): its state's activation key and its
// configuration, open while its state is on. An ended entry stays in the list until the list is pruned, as the pull's do. The
// entry is the modifier, so its anchor stays with it: activation writes only the body's rope block (
// status, StartLength, rate), so a rope hung again behind an ended one keeps the anchor it had (placed: the configure set it once,
// with the point and entity of placedAt).
type ropeEntry struct {
	key      [3]int
	cfg      RopeConfig
	end      int
	open     bool
	anchor   [3]float64 // the anchor in the world (the modifier's +0x20), as it was last known (ropeAnchor)
	placed   bool
	placedAt RopeConfig
}

// ropeSlot is the rope's side of the list: its entries, the modifier whose block the state holds while the flag is set (nil: the
// flag is clear), and the rope the match last gave the mover (want, for the next tick).
type ropeSlot struct {
	entries []*ropeEntry
	hung    *rope
	want    *RopeConfig
	wantKey [3]int
	pruned  int
}

// rope is the hung modifier: its configuration and its block. The attach point the reel keeps (the modifier's +0x60) is read
// only on a tick of another length than 16 ms, which the server does not run.
type rope struct {
	key   [3]int
	cfg   RopeConfig
	block RopeBlock
	entry *ropeEntry // the list's entry, which keeps the anchor
}

// SetRope gives the mover the rope the body's statescript has on (cfg nil: none), named by its state's activation. The mover
// hangs, configures or ends the modifier at the start of its next tick (ropeHang), as it does the pull.
func (m *Mover) SetRope(cfg *RopeConfig, key [3]int) {
	m.ropes.want, m.ropes.wantKey = cfg, key
}

// ropeHang is the list's step for the ropes at the start of a tick: the entry of the state that is on takes the
// configuration the match gives (the anchor is placed again only when its point or entity changed, placeAnchor) or is added, one whose state went ends; then, in the list's order, an entry that
// acts while the flag is clear activates the rope and an ended entry while the flag is set deactivates it.
// So behind a rope that ended earlier, still listed, the rope is deactivated and activated again at every
// tick: its length is StartLength again and the reel makes it the distance at the tick's start (vm MEASURED it, the 2026-10-17
// 21:57 session's second claw). The list is pruned as the pull's (mover.held.prune_window).
func (m *Mover) ropeHang(tick int) {
	s := &m.ropes
	want, key := s.want, s.wantKey
	found := false
	for _, e := range s.entries {
		if e.open && (want == nil || e.key != key) {
			e.open, e.end = false, tick
		}
		if e.open {
			e.cfg, found = *want, true
		}
	}
	if want != nil && !found {
		s.entries = append(s.entries, &ropeEntry{key: key, cfg: *want, open: true})
	}
	for _, e := range s.entries {
		if e.open && s.hung == nil {
			s.hung = &rope{key: e.key, cfg: e.cfg, block: RopeBlock{Status: ropeHeld, Length: f32(e.cfg.StartLength), Rate: f32(e.cfg.Rate)}, entry: e}
		}
		if !e.open && s.hung != nil {
			s.hung = nil
		}
	}
	if s.hung != nil && want != nil {
		s.hung.cfg = *want
		if e := s.hung.entry; !e.placed || e.placedAt.Point != want.Point || e.placedAt.Entity != want.Entity {
			m.placeAnchor(s.hung)
		}
	}
	if m.HasCorrected && m.Corrected != s.pruned {
		s.pruned = m.Corrected
		kept := s.entries[:0]
		for _, e := range s.entries {
			if e.open || e.end >= m.Corrected-m.r.pullPrune {
				kept = append(kept, e)
			}
		}
		s.entries = kept
	}
}

// Rope is the rope's block while it is hung.
func (m *Mover) Rope() (RopeBlock, bool) {
	if m.ropes.hung == nil {
		return RopeBlock{}, false
	}
	return m.ropes.hung.block, true
}

// RopeStatus is the status of the rope block (+0xC0: 1 held, 2 broken) while the state of the key hangs the rope, 0 while it
// does not. The state's update reads it and aborts on 2.
func (m *Mover) RopeStatus(key [3]int) int {
	if r := m.ropes.hung; r != nil && r.key == key {
		return r.block.Status
	}
	return 0
}

// Roped reports whether a rope is hung or wanted: a step may then ask where its anchor's entity stands (SetEntityFrames).
func (m *Mover) Roped() bool { return m.ropes.hung != nil || m.ropes.want != nil }

// RopeRecord is the rope's block as the record sends it (world.RopeFlag with the second optional sub-structure), nil while no
// rope is hung.
func (m *Mover) RopeRecord() *world.RopeBlock {
	if m.ropes.hung == nil {
		return nil
	}
	b := m.ropes.hung.block
	return &world.RopeBlock{Status: uint8(b.Status), Length: b.Length, Rate: b.Rate, Frames: uint16(b.Frames)}
}

// EntityFrames is where an entity stands and how it is turned now (a quaternion x, y, z, w), as the server poses it for the
// client's view; false for an entity it does not know.
type EntityFrames func(entity uint32) (position [3]float64, rotation [4]float64, ok bool)

// SetEntityFrames gives the mover the frames its rope's anchor is kept in; nil: none is known.
func (m *Mover) SetEntityFrames(f EntityFrames) { m.frames = f }

// SetPureWorld gives the mover the world's word that its rays' answers only read (the match's raysOnlyAnswer): a probe whose
// answer goes unused then leaves out the asks that only make that answer (reparent), and a fall's look-ahead asks less (peekSteps).
func (m *Mover) SetPureWorld(f func() bool) { m.pureWorld = f }

// placeAnchor is the configure's part for the anchor (+0x20): the point put in the world by its
// entity's frame, or the point itself with no entity or one that is not found. The client runs it at the state's begin and when
// a variable it read changes, not every tick: the one node has m_updateContinuously false (0x14E4 n47), so
// updates never configure it again.
func (m *Mover) placeAnchor(r *rope) {
	r.entry.anchor, r.entry.placed, r.entry.placedAt = vector32(r.cfg.Point), true, r.cfg
	m.ropeAnchor()
}

// ropeAnchor is the anchor: with no entity (+0x70 invalid) the world point at +0x20; with one that is found, the
// kept point (+0x30) put in the world by the entity's (bone's, +0x74) matrix now, written back to +0x20; with one that
// is not found, +0x20 as it was: the place the anchor last had. So the anchor of a rope caught on a moving object rides it (the
// grapple writes the catch in its space), and one on an object that is gone (an Ice Wall piece that broke) stays where it was
// until the graph ends the rope (0x14E4 n112). HYPOTHESIS (gap-rope): the bone is the entity's own frame (the server writes none)
// and the matrix carries no scale; refuted by a caught object whose bone moves apart from it.
func (m *Mover) ropeAnchor() [3]float64 {
	r := m.ropes.hung
	if r.cfg.Entity != 0 && m.frames != nil {
		if at, q, ok := m.frames(r.cfg.Entity); ok {
			t := rotateBy([4]float32{float32(q[0]), float32(q[1]), float32(q[2]), float32(q[3])}, r.cfg.Point, false)
			r.entry.anchor = vector32([3]float64{at[0] + t[0], at[1] + t[1], at[2] + t[2]})
		}
	}
	return r.entry.anchor
}

// RopeAnchor is the place in the world the hung rope's anchor is at (ropeAnchor); false while no rope is hung.
func (m *Mover) RopeAnchor() ([3]float64, bool) {
	if m.ropes.hung == nil {
		return [3]float64{}, false
	}
	return m.ropeAnchor(), true
}

// ropePoint is the attach point: the feet plus the offset turned by the body's rotation. The
// body's rotation is its yaw; the data's one offset is (0, 0.7, 0), which no yaw turns.
func (m *Mover) ropePoint() [3]float64 {
	o := m.ropes.hung.cfg.Offset
	angle := float64(m.Yaw) * turn
	s, c := math.Sin(angle), math.Cos(angle)
	return vector32([3]float64{m.Position[0] + o[0]*c + o[2]*s, m.Position[1] + o[1], m.Position[2] - o[0]*s + o[2]*c})
}

// ropeReel is the step before the move: while held and the reel is set, the attach point is kept (+0x60), the
// block's rate is the modifier's, the length becomes the shorter of itself and the distance from the attach point to the anchor,
// then grows by the rate times the tick; a length past [MinLength, MaxLength] becomes that end.
func (m *Mover) ropeReel(dt float64) {
	r := m.ropes.hung
	if r == nil || r.block.Status != ropeHeld || !r.cfg.Reel {
		return
	}
	d := sub3(m.ropeAnchor(), m.ropePoint())
	distance := f32(math.Sqrt(squares(d[0], d[1], d[2])))
	b := &r.block
	b.Rate = f32(r.cfg.Rate)
	if distance < b.Length {
		b.Length = distance
	}
	length := f32(b.Length + f32(dt*b.Rate))
	switch {
	case length < r.cfg.MinLength:
		b.Length = f32(r.cfg.MinLength)
	case length > r.cfg.MaxLength:
		b.Length = f32(r.cfg.MaxLength)
	default:
		b.Length = length
	}
}

// ropeAfterMove is the step after the move: the correction of the position it adds to the second
// move's target, and whether it asks for that move. A rope held at the step always asks, also when it
// breaks there (a rope whose counted frames last its break time, unless that is at most mover.rope.break_min) and its
// correction is none. The correction puts the attach point back on the sphere of the length about the anchor, both points on
// the grid first; on the ground it has no vertical part unless it rises faster than LiftSpeed,
// which lifts the body off the ground. A tick of another length than 16 ms takes the speed from the
// start's attach point scaled to it; the server's ticks are 16 ms.
func (m *Mover) ropeAfterMove(dt float64) ([3]float64, bool) {
	r := m.ropes.hung
	if r == nil || r.block.Status != ropeHeld {
		return [3]float64{}, false
	}
	b := &r.block
	if !(r.cfg.BreakTime <= m.r.rope.breakMin || f32(float64(b.Frames)*f32(float64(m.quantaUS)*1e-6)) < r.cfg.BreakTime) {
		b.Status = ropeBroken
		return [3]float64{}, true
	}
	a := m.ropeAnchor()
	p := m.ropePoint()
	onSphere := p
	if d := sub3(p, a); squares(d[0], d[1], d[2]) > f32(b.Length*b.Length) {
		k := inverseLength(squares(d[0], d[1], d[2]))
		onSphere = add32(scale32(scale32(d, k), b.Length), a)
	}
	correction := sub3(quantised(onSphere), quantised(p))
	up := 0.0
	if dt > 0 {
		up = f32(correction[1] / dt)
	}
	if !(up > 0) || !(up > r.cfg.LiftSpeed) {
		if m.flags&m.r.inAir == 0 {
			correction[1] = 0
		}
	} else {
		m.leaveGround()
	}
	return correction, true
}

// leaveGround is the client's lift off the ground: the air ticks 0 when neither the jump nor the fell flag was set,
// the jump flag cleared and the fell flag set.
func (m *Mover) leaveGround() {
	if m.flags&(jumpedFlag|fellFlag) == 0 {
		m.AirTicks = 0
	}
	m.flags = m.flags&^(jumpedFlag|fellFlag) | fellFlag
}

// secondMove moves the body by a correction after the move: the character move (+0x78) of the
// target less the place, and the velocity gains the
// correction over the step as the move's planes clip it, with no vertical part on the ground, added in
// float32.
func (m *Mover) secondMove(correction [3]float64, dt float64) {
	body := m.engineBody()
	step := f32(f32(dt) * m.timeScale)
	result := body.Move(contacts.V3Of(correction[0], correction[1], correction[2]), step, m.r.rounds, true)
	m.touched(result)
	var gained [3]float64
	if step > tinyF {
		v := contacts.ClipVelocity(contacts.V3Of(correction[0]/step, correction[1]/step, correction[2]/step), result.Planes)
		gained = [3]float64{float64(v[0]), float64(v[1]), float64(v[2])}
		if m.flags&m.r.inAir == 0 {
			gained[1] = 0
		}
	}
	lift := m.lift()
	m.Position = [3]float64{f32(float64(result.Position[0])), f32(float64(result.Position[1]) - lift), f32(float64(result.Position[2]))}
	m.Velocity = add32(m.Velocity, gained)
}

// ropeCount is the modifiers' last step: the frames the attach point is past the length plus the slack.
// The move calls it before it returns, so on the state off the grid.
func (m *Mover) ropeCount() {
	r := m.ropes.hung
	if r == nil || r.block.Status != ropeHeld || !(r.cfg.BreakTime > 0) {
		return
	}
	d := sub3(m.ropeAnchor(), m.ropePoint())
	distance := 0.0
	if squared := squares(d[0], d[1], d[2]); squared > epsilonSq {
		distance = exactLength(squared)
	}
	if distance <= f32(r.block.Length+m.r.rope.slack) {
		r.block.Frames = 0
	} else {
		r.block.Frames++
	}
}

// ropeFrame is the up of the rope's velocity phase: in the air, the direction from the attach point to the anchor,
// turned to point up ((0, 1, 0) when they meet); false when there is no rope or the body is on the ground, where the context is
// the mover's own (groundRopeUp).
func (m *Mover) ropeFrame() ([3]float64, bool) {
	if m.ropes.hung == nil || m.flags&m.r.inAir == 0 {
		return [3]float64{}, false
	}
	u, length := unitOf(sub3(m.ropeAnchor(), m.ropePoint()), [3]float64{0, 1, 0})
	if length < 0 {
		u = [3]float64{0, 1, 0}
	}
	if u[1] < 0 {
		u = [3]float64{-u[0], -u[1], -u[2]}
	}
	return u, true
}

// groundRopeUp is the up the acceleration runs with while a rope is hung and the body is on the ground (CODE): the rope's phase
// takes the mover's whenever the flag is set; on the ground its context is the mover's own
// , whose +16 is the ground's normal when the probe found ground, and the
// acceleration runs with the mover's up (+0xB0) swapped for it. Friction, the cap and gravity are the
// mover's own. Without a rope or ground it is the world's up.
func (m *Mover) groundRopeUp(grounded bool, normal [3]float64) [3]float64 {
	if m.ropes.hung == nil || !grounded {
		return [3]float64{0, 1, 0}
	}
	return vector32(normal)
}

// ropeVelocityPhase is the rope's velocity phase in the air: the context's up is the
// rope's direction, its vertical speed the velocity along it and its horizontal velocity the rest. The air's friction slows that
// horizontal velocity and the drag acts along the up; the acceleration runs with the mover's up swapped for the
// rope's, so the input pushes square to the rope along the context's axes (ropeAxes); the cap
// runs with the mover's own up, on the velocity square to the world's up, against the context's horizontal speed and its
// forward axis; gravity is the world's (the caller's).
func (m *Mover) ropeVelocityPhase(s *tickState, grounded bool, up [3]float64) {
	v := vector32(m.Velocity)
	along := f32(f32(f32(v[1]*up[1])+f32(v[0]*up[0])) + f32(v[2]*up[2]))
	across := sub3(v, scale32(up, along))
	m.frictionIn(s.dt, across, along, grounded, &up)
	forward := [3]float64{s.axes[0], 0, s.axes[1]}
	if f, ok := ropeAxes(forward, up); ok {
		forward = f
	}
	// The acceleration is the flat one in the frame whose up is the rope: the velocity and the context's forward are turned into
	// it, and the velocity back.
	flat := toFrame(forward, up, true)
	m.Velocity = vector32(toFrame(m.Velocity, up, true))
	m.accelerate(s.dt, s.right, s.forward, [2]float64{f32(flat[0]), f32(flat[2])}, grounded)
	m.Velocity = vector32(toFrame(m.Velocity, up, false))
	// the cap's direction speed dots the context's forward with the velocity square to the world's up
	m.capSpeedFrom(exactLength(squares(across[0], across[1], across[2])), [2]float64{forward[0], forward[2]})
}

// ropeAxes are the rope context's input axes:
// c = up x forward and the new forward c x up, each made unit, so the forward is the mover's laid square to the rope. false (the
// context's axes kept) when either vector has no length or the forward lies along the rope (|cos| within 1.1920929e-06 of 1).
// HYPOTHESIS (gap-rope; vm's): the turn into the plane square to the rope is the shortest one (toFrame).
func ropeAxes(forward, up [3]float64) ([3]float64, bool) {
	a, la := unitOf(forward, [3]float64{})
	u, lu := unitOf(up, [3]float64{})
	if la < 0 || lu < 0 {
		return forward, false
	}
	cos := f32(f32(f32(u[1]*a[1])+f32(u[0]*a[0])) + f32(u[2]*a[2]))
	if math.Abs(f32(math.Abs(cos)-1)) <= 1.1920929e-06 {
		return forward, false
	}
	c, _ := unitOf(cross32(u, a), [3]float64{})
	f, _ := unitOf(cross32(c, u), [3]float64{})
	return f, true
}

// cross32 is a x b float32 as the SSE shuffles take it.
func cross32(a, b [3]float64) [3]float64 {
	return [3]float64{
		f32(f32(a[1]*b[2]) - f32(a[2]*b[1])),
		f32(f32(a[2]*b[0]) - f32(a[0]*b[2])),
		f32(f32(a[0]*b[1]) - f32(a[1]*b[0])),
	}
}

// toFrame turns a vector by the shortest turn that takes up (0, 1, 0) to u (back: by its inverse).
func toFrame(v, u [3]float64, back bool) [3]float64 {
	k := [3]float64{u[2], 0, -u[0]} // up x u
	s2 := k[0]*k[0] + k[2]*k[2]
	if s2 < epsilonSq {
		if u[1] < 0 {
			return [3]float64{-v[0], -v[1], -v[2]}
		}
		return v
	}
	c := u[1]
	if back {
		k = [3]float64{-k[0], 0, -k[2]}
	}
	cross := [3]float64{k[1]*v[2] - k[2]*v[1], k[2]*v[0] - k[0]*v[2], k[0]*v[1] - k[1]*v[0]}
	dot := k[0]*v[0] + k[2]*v[2]
	f := (1 - c) / s2
	return [3]float64{v[0]*c + cross[0] + k[0]*dot*f, v[1]*c + cross[1] + k[1]*dot*f, v[2]*c + cross[2] + k[2]*dot*f}
}

func quantised(a [3]float64) [3]float64 {
	return [3]float64{quantise(a[0]), quantise(a[1]), quantise(a[2])}
}

// squares is x*x + y*y + z*z in float32 as the client sums it (the products, then (y + x) + z).
func squares(x, y, z float64) float64 {
	return f32(f32(f32(y*y)+f32(x*x)) + f32(z*z))
}

// exactLength is the client's length of a vector from its squared length: 0 when it is at most the smallest
// normal float, else the square root refined by one Newton step from 1 / sqrt.
func exactLength(squared float64) float64 {
	if squared <= epsilonSq {
		return 0
	}
	r := f32(1.0 / f32(math.Sqrt(squared)))
	return f32(squared * f32(f32(3.0-f32(squared*f32(r*r)))*f32(r*0.5)))
}

// accelerateUp is accelerate with the mover's up (+0xB0) swapped for up, as a rope's phase on a slope runs it (groundRopeUp;
// , float32 as it): the velocity's part square to up is the one turned toward the wish, whose
// direction stays the context's (square to the world's up), so the step's three parts are all added to the velocity (addps,
// ) and a step on a slope has a vertical part. With the world's up the part is (x, 0, z) exactly and this is the mover's
// own flat step.
func (m *Mover) accelerateUp(dt, right, forward float64, axes [2]float64, grounded bool, up [3]float64) {
	d := m.values
	wx, wz, wish := m.wish(right, forward, axes)
	var rate float64
	switch {
	case grounded:
		rate = d.AccelGround
	case m.flags&touchingFlag != 0:
		rate = d.AccelAirTouching
	default:
		rate = m.airControl(d.AccelAir)
	}
	step := f32(f32(rate*d.RunForward) * f32(dt))
	v := vector32(m.Velocity)
	along := f32(f32(f32(v[1]*up[1])+f32(v[0]*up[0])) + f32(v[2]*up[2]))
	vx, vy, vz := f32(v[0]-f32(along*up[0])), f32(v[1]-f32(along*up[1])), f32(v[2]-f32(along*up[2]))
	sq := squares(vx, vy, vz)
	ux, uy, uz := vx, vy, vz
	speed := -1.0
	if sq >= epsilonSq {
		k := inverseLength(sq)
		ux, uy, uz = f32(vx*k), f32(vy*k), f32(vz*k)
		speed = f32(k * sq)
	}
	target := wish
	if wish > 0 {
		target = math.Max(speed, wish)
	}
	cx, cy, cz := f32(speed*ux), f32(speed*uy), f32(speed*uz)
	dx, dy, dz := f32(f32(target*wx)-cx), f32(-cy), f32(f32(target*wz)-cz) // the wish has no part along the world's up
	dsq := squares(dx, dy, dz)
	if dsq <= epsilonSq {
		return
	}
	delta := exactLength(dsq)
	if !(delta > 0 && target > 0) {
		return
	}
	k := math.Max(math.Min(f32(step/delta), 1.0), 0.0)
	nx, ny, nz := f32(f32(k*dx)+cx), f32(f32(k*dy)+cy), f32(f32(k*dz)+cz)
	if speed > tinyF && f32(f32(wx*cx)+f32(wz*cz)) > 0 {
		s := inverseLength(squares(nx, ny, nz))
		length := f32(math.Min(step, f32(target-speed)) + speed)
		nx, ny, nz = f32(f32(nx*s)*length), f32(f32(ny*s)*length), f32(f32(nz*s)*length)
	}
	gy := m.Velocity[1]
	if gained := f32(ny - cy); gained != 0 {
		gy = f32(gy + gained)
	}
	m.Velocity = [3]float64{f32(m.Velocity[0] + f32(nx-cx)), gy, f32(m.Velocity[2] + f32(nz-cz))}
}
