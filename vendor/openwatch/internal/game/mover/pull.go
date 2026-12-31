// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/world"
)

// The pull: the held flight of a MoveTo on a body with a mover, as the client's mover modifier class 1 runs it (after
// commit c6a7e5c6, mover/held.go; named the pull here, since held is the rewind's hold). CODE: the
// factory case 1, the constructor, 0xC0 bytes; the MoveTo state's enter hangs it
// from the state's frame + 1 to its end's frame + 1, and its configure writes it: +0x20 the
// destination, +0x50 the unit way to it from the body at the configure ((0, 0, 1) when the two are within 1.18e-36 squared),
// +0x68 the top speed (m_speed, or the way over m_fixedDuration when that is above 1.19e-4; at least 1.19e-4), +0x6C m_accel,
// +0x70 m_decelDistance, +0x74 m_durationUntilGoingPerfectlyStraight, +0x78 m_stuckRadius squared, +0x7C m_stuckTimeout, +0x80, +0x84, +0x88 the exit caps
// m_maxHorizSpeedOnEnd, m_maxVertSpeedOnEnd, m_maxTotalSpeedOnEnd, +0x97 m_enforceEndSpeedOnAbort, +0x99 whether the state's graph is the one whose pull stops past its
// destination. Its steps:
// - the activation: flag 0x10 in the state, the block at state +0xA0 (the progress point the body's place,
// no steps counted, the status 1), the body off the ground unless it is in the air (flags & 0x80000C), out of
// any parent's frame, the air ticks (state +0x10) 0;
// - phase 1 while the status is 1 or 3: no ground probe, landing, jump or crouch; the flag 0x80000 goes
// and the body stands up; phase 3: no ground snap or spring;
// - the velocity phase in place of the air control, friction, acceleration and gravity: the way to the
// destination, the end tests, the sideways bleed and the speed along the way;
// phase 5 (+0x68): no velocity entries;
// - the move is the mover's own (no step of the modifier at +0x80 or +0x88), so a wall clips the pull's part into it;
// - after the move a pull of the stopping graph whose way points against the configure's way stops;
// - the deactivation: with m_enforceEndSpeedOnAbort the velocity becomes its exit velocity; the flag goes.
// The state's update reads the status in the same frame (2: it aborts, 4: it finishes;
// movement-abilities.md "StateMoveTo").

// PullConfig is a pull's configuration as the state's configure leaves it in the modifier.
type PullConfig struct {
	Destination [3]float64 // +0x20
	Direction   [3]float64 // +0x50: the way to the destination at the configure, a unit vector
	Top         float64    // +0x68: m/s
	Accel       float64    // +0x6C: top speeds a second
	Slow        float64    // +0x70: the distance inside which the speed goes to the exit speed
	Lateral     float64    // +0x74: seconds to lose the sideways velocity
	Progress    float64    // +0x78 is its square: the distance that counts as progress
	Stuck       float64    // +0x7C: seconds without progress that end the pull
	CapFlat     float64    // +0x80
	CapUp       float64    // +0x84
	CapTotal    float64    // +0x88
	ExitOnDrop  bool       // +0x97: the deactivation gives the exit velocity
	StopPast    bool       // +0x99: a pull whose way turns against Direction stops
	// IgnoreBackwards is m_ignoreBackwardsVelocity: the lead
	// pullFollow gives the destination keeps no backward part of the entity's motion in its frame.
	IgnoreBackwards bool
	// Entity is the MoveTo's m_destinationEntity (0: none), in whose frame Local, the configured point (+0x30), lies: each step
	// the destination is where the entity has the point now (pullFollow).
	Entity uint32
	Local  [3]float64
}

// PullBlock is the movement state's block (+0xA0) while the modifier is hung (flag 0x10).
type PullBlock struct {
	Progress [3]float64 // +0x00: the last place the pull made progress from
	Count    int        // +0x10: the steps since without progress
	Status   int        // +0x14
}

// The statuses of a pull's block.
const (
	PullFlying  = 1
	PullStopped = 2
	PullLanding = 3 // the step before landed on the destination: the next one arrives
	PullArrived = 4
)

const (
	pullMinSpeed = 1.1920929e-4 // the least top speed
	pullNear     = 1.1920929e-5 // the end test's squared distance to the destination, the bleed's and the caps' zero
	pulledFlag   = 0x10         // the movement state's flag while the modifier is hung
)

// pullSlot is the client's list of the class's modifiers on the mover (+0x500, 0x30-byte entries: the first tick, the tick after
// the last, the modifier), the block they share in the movement state (+0xA0, while flag 0x10 is set) and the pull the match
// last gave the mover (want, for the next tick).
type pullSlot struct {
	entries []*pullEntry
	block   PullBlock
	want    *PullConfig
	wantKey [3]int
	pruned  int // the correction frame the list was last pruned at
}

// pullEntry is one modifier of the list: its state's activation key, its configuration, the tick it acts from and the tick after
// its last (open while its state is on).
type pullEntry struct {
	key        [3]int
	cfg        PullConfig
	start, end int
	open       bool
	activated  bool // it has been activated: an activation again keeps its block
	prop       bool // the destination, a fixed point (no Entity), stood on a breakable prop when the pull was hung (pullGroundLost)
}

// SetPull gives the mover the pull the body's statescript has on (cfg nil: none), named by its state's activation. The mover
// hangs, configures or ends the modifier at the start of its next tick, so the flag 0x10 comes in the state's frame + 1 and goes in
// its end's frame + 1.
func (m *Mover) SetPull(cfg *PullConfig, key [3]int) {
	m.pull.want, m.pull.wantKey = cfg, key
}

// pullLive is the entry that acts this tick (the one whose state is on); nil when none does.
func (m *Mover) pullLive() *pullEntry {
	for _, e := range m.pull.entries {
		if e.open {
			return e
		}
	}
	return nil
}

// PullStatus is the status of the block of the pull the key names; 0 while that pull is not hung.
func (m *Mover) PullStatus(key [3]int) int {
	if e := m.pullLive(); e != nil && e.key == key && m.flags&pulledFlag != 0 {
		return m.pull.block.Status
	}
	return 0
}

// pullHang is the list's step at the start of a tick: the pull the match gave the mover acts from this tick (a new
// entry) or takes its configuration again, one whose state went ends at this tick; then each entry in the list's order is
// activated when it acts and the flag is clear or deactivated when it has ended and the flag is set
// . An ended entry stays in the list until the client prunes it against the frame of a state of its own
// body the server sent it, so behind a pull that
// ended earlier in a life the modifier is deactivated and activated again at every tick (MEASURED by vm's 2026-10-16 20:05
// session: the first hook's bleed went by 1 / (18.75 - n) at its n-th step, the later ones' by 1 / 18.75 at every step).
func (m *Mover) pullHang(tick int) {
	want, key := m.pull.want, m.pull.wantKey
	found := false
	for _, e := range m.pull.entries {
		if e.open && (want == nil || e.key != key) {
			e.open, e.end = false, tick
		}
		if e.open {
			e.cfg, found = *want, true
		}
	}
	if want != nil && !found {
		m.pull.entries = append(m.pull.entries, &pullEntry{key: key, cfg: *want, start: tick, open: true, prop: want.Entity == 0 && m.propUnder(want.Destination)})
	}
	for _, e := range m.pull.entries {
		if e.open && m.flags&pulledFlag == 0 {
			m.pullActivate(e)
		}
		if !e.open && m.flags&pulledFlag != 0 {
			m.pullDeactivate(e.cfg)
		}
	}
	if m.HasCorrected && m.Corrected != m.pull.pruned {
		m.pull.pruned = m.Corrected
		kept := m.pull.entries[:0]
		for _, e := range m.pull.entries {
			if e.open || e.end >= m.Corrected-m.r.pullPrune {
				kept = append(kept, e)
			}
		}
		m.pull.entries = kept
	}
}

// maxFramesLeft is how many ticks ahead PullFramesLeft looks.
const maxFramesLeft = 64

// PullFramesLeft is how many ticks on the pull the key names arrives: the tick whose step finds it arrived (status 4), whose
// frame the state's update ends in. It steps a copy of the pull's velocity phase from where the body is, its moves straight:
// it cannot foresee a wall that stops it (that stop aborts the state, a change the frame then carries). False when the pull is
// not hung and flying, when it stops or when it arrives no sooner than maxFramesLeft ticks on. After glorp-doom's
// moveTo.FramesLeft, which steps the flight of its own nodes the same way (driver deltaBuild.landing). A destination on an
// entity goes on by how far the entity took the point over its last tick, each tick (pullDrift).
// shortcut: the entity's point goes on in a straight line (glorp-doom's moveTo.FramesLeft shortcut); upgrade to the carrier's
// pose at the peeked tick if a game check shows the landing window miss on a turning lift.
func (m *Mover) PullFramesLeft(key [3]int) (int, bool) {
	e := m.pullLive()
	if e == nil || e.key != key || !m.pullOn() {
		return 0, false
	}
	peek, entry := *m, *e
	peek.pull.entries, peek.carrier = []*pullEntry{&entry}, nil
	base, drift, follows := m.pullDrift(&e.cfg)
	dt := m.pullDT()
	for n := 1; n <= maxFramesLeft; n++ {
		if follows {
			for k := range base {
				entry.cfg.Destination[k] = f32(base[k] + drift[k]*float64(n))
			}
		}
		peek.pullVelocityPhase()
		switch peek.pull.block.Status {
		case PullArrived:
			return n, true
		case PullStopped:
			return 0, false
		}
		for k := range peek.Position {
			peek.Position[k] = f32(peek.Position[k] + f32(peek.Velocity[k]*dt))
		}
		if peek.pullAfterMove(); peek.pull.block.Status == PullStopped {
			return 0, false
		}
	}
	return 0, false
}

// PullRecord is the movement state's pull block while the modifier is hung (flag 0x10), nil otherwise: the client's
// prediction keeps the flag and the block (+0xA0) for the whole flight, so the records carry both.
func (m *Mover) PullRecord() *world.PullBlock {
	if m.flags&pulledFlag == 0 {
		return nil
	}
	b := m.pull.block
	return &world.PullBlock{Progress: b.Progress, Count: uint16(b.Count), Status: uint8(b.Status)}
}

// pullActivate is the activation: flag 0x10, a new block, the body off the ground unless it is in the air (:
// the air ticks zeroed when neither the jump nor the fell flag was set, the jump flag cleared and the fell flag set), out of any
// parent's frame with the carrier's velocity, the air ticks 0. An entry activated again keeps its block:
// the activation takes the block the modifier holds when its +0x98 is set, which the configure copies from the state's
// block when the state's +0x1C0 is set and the flag is on. HYPOTHESIS (gap-ability-movement; vm's): the state configures its
// modifier again every frame, so the block an activation takes is the last tick's; refuted by a re-activated pull whose stuck
// count starts again (vm MEASURED it does not: the 2026-10-16 20:05 hook of 6014 ended stopped at 6094, 3 ticks after the count
// kept from 6072 reaches the stuck time).
func (m *Mover) pullActivate(e *pullEntry) {
	m.flags |= pulledFlag
	if !e.activated {
		m.pull.block = PullBlock{Progress: m.Position, Status: PullFlying}
		e.activated = true
	}
	if m.flags&m.r.inAir == 0 {
		if m.flags&(jumpedFlag|fellFlag) == 0 {
			m.AirTicks = 0
		}
		m.flags = m.flags&^(jumpedFlag|fellFlag) | fellFlag
	}
	if m.parent != 0 {
		m.Velocity = add32(m.Velocity, m.carrierVelocity)
		m.parent, m.parentSub = 0, 0
	}
	m.AirTicks = 0
}

// pullDeactivate is the deactivation: with m_enforceEndSpeedOnAbort the velocity becomes its exit velocity; the flag goes.
// KeepCutPull skips the exit only for a pull toward another entity (m_destinationEntity, as Chain Hook's toward Roadhog): a flight
// toward a point, as Shield Bash's cut on its hit, keeps the exit, or it would fly on at its top speed.
func (m *Mover) pullDeactivate(cfg PullConfig) {
	if cfg.ExitOnDrop && !(m.KeepCutPull && cfg.Entity != 0 && m.pullCut()) {
		m.Velocity = pullExit(cfg, vector32(m.Velocity))
	}
	m.flags &^= pulledFlag
}

// pullCut reports whether the pull ended while it still flew (its state cut short, as Whole Hog cuts Chain Hook's), not
// arrived or stuck.
func (m *Mover) pullCut() bool {
	s := m.pull.block.Status
	return s == PullFlying || s == PullLanding
}

// pullOn reports whether a pull takes the tick: it acts, the flag is set and the status is 1 or 3.
func (m *Mover) pullOn() bool {
	s := m.pull.block.Status
	return m.flags&pulledFlag != 0 && m.pullLive() != nil && (s == PullFlying || s == PullLanding)
}

// pullTick is a tick under the pull: the phases it takes (no ground, landing, jump, crouch, spring or velocity entries; the body
// stood up), its velocity phase, then the mover's own move.
func (m *Mover) pullTick(s *tickState, tick int) {
	m.flags &^= notGroundUnder
	m.stance(false)
	m.landed = false
	m.pullVelocityPhase()
	m.takeThrottles(s, tick)
	m.fallAfter(m.move(s.dt, [3]float64{0, 1, 0}))
	m.pullAfterMove()
	m.noteStanding()
	m.noteOutOfWorld()
	m.keepSnapshot(s.frame)
}

// pullDT is the modifier's tick: the frame's microseconds as a float times 1e-6.
func (m *Mover) pullDT() float64 { return f32(float64(m.quantaUS) * f32(1e-6)) }

// pullWay is the context: the destination and the unit way to it from the body's place ((0, 0, 1) on it).
func (m *Mover) pullWay() (dest, dir [3]float64) {
	dest = vector32(m.pullLive().cfg.Destination)
	d := sub3(dest, vector32(m.Position))
	sq := dot3(d, d)
	if sq < epsilonSq {
		return dest, [3]float64{0, 0, 1}
	}
	return dest, scale32(d, inverseLength(sq))
}

// pullFollow puts the destination where the destination entity has taken its point: at every step, with
// the entity valid and found, the destination +0x20 is the entity's matrix times the configured point +0x30
// ; with none it stays as it was. When the configured point is not zero
// it then leads by the entity's velocity times the step: how far the entity's origin went over its last tick
// (the carrier's pose a tick before), the step being that tick. After glorp-doom's moveTo.follow, whose moving-deck test this
// passes (TestDoomfistsSlamOnAMovingDeckLandsWhereTheDeckTookItsPoint). With IgnoreBackwards the motion is taken into the
// entity's frame and its forward part (z) held at 0 or more before it leads: Chain Hook's victim (01C9 n0)
// is pulled to where a Roadhog backing off is, not past him.
// shortcut: m_destinationBone, m_extrapolateDstPos and m_destinationDistanceOffset are not read (0B27 n18 sets none; 01C9 n0 sets
// m_extrapolateDstPos, whose extra lead is a float of the entity's world, -, not known); upgrade when one is.
func (m *Mover) pullFollow(h *pullEntry) {
	cfg := &h.cfg
	if cfg.Entity == 0 || m.carrier == nil {
		return
	}
	at, rotation, ok := m.carrier(cfg.Entity, 0, false)
	if !ok {
		return
	}
	dest := fromFrame(at, rotation, cfg.Local)
	if cfg.Local != ([3]float64{}) {
		if was, _, known := m.carrier(cfg.Entity, 0, true); known {
			step := [3]float64{at[0] - was[0], at[1] - was[1], at[2] - was[2]}
			if local := rotateBy(rotation, step, true); cfg.IgnoreBackwards && local[2] < 0 {
				local[2] = 0
				step = rotateBy(rotation, local, false)
			}
			for k := range dest {
				dest[k] = f32(dest[k] + f32(step[k]))
			}
		}
	}
	cfg.Destination = dest
}

// pullDrift is the destination pullFollow puts the pull's on now and how far its entity took the point over its last tick (zero
// when the carrier does not know where it stood a tick before); false when the pull follows no entity.
func (m *Mover) pullDrift(cfg *PullConfig) (base, drift [3]float64, follows bool) {
	if cfg.Entity == 0 || m.carrier == nil {
		return base, drift, false
	}
	at, rotation, ok := m.carrier(cfg.Entity, 0, false)
	if !ok {
		return base, drift, false
	}
	h := pullEntry{cfg: *cfg}
	m.pullFollow(&h)
	base = h.cfg.Destination
	if was, wasRotation, known := m.carrier(cfg.Entity, 0, true); known {
		now, before := fromFrame(at, rotation, cfg.Local), fromFrame(was, wasRotation, cfg.Local)
		for k := range drift {
			drift[k] = now[k] - before[k]
		}
	}
	return base, drift, true
}

// pullVelocityPhase is the velocity phase.
func (m *Mover) pullVelocityPhase() {
	h := m.pullLive()
	m.pullFollow(h)
	dest, dir := m.pullWay()
	if m.pullEnds(h, dest) {
		return
	}
	dt := m.pullDT()
	// the sideways bleed: a share ((n + 1) / k - n / k) / (1 - n / k) of the sideways velocity goes, k the lateral
	// time in ticks and n the air ticks (0 at the activation), which the bleed counts up; all of it with no lateral time left
	v := vector32(m.Velocity)
	side := sub3(v, scale32(dir, dot3(v, dir)))
	if k := f32(h.cfg.Lateral / dt); k > pullNear {
		inverse := f32(1 / k)
		done := f32(inverse * float64(m.AirTicks))
		if f32(1-done) > pullNear {
			side = scale32(side, f32(f32(f32(float64(m.AirTicks)+1)*inverse)-done)/f32(1-done))
		}
	}
	m.Velocity = sub3(v, side)
	m.AirTicks++
	// the speed along the way: toward the top speed by top x acceleration x dt, inside the slow distance brought
	// down toward the exit speed; a step that would pass the destination lands on it with the remainder's exit velocity
	cfg := h.cfg
	v = m.Velocity
	along := dot3(v, dir)
	change := f32(f32(cfg.Top*cfg.Accel) * dt)
	speed := min(f32(change+along), cfg.Top)
	if along >= cfg.Top {
		speed = max(f32(along-change), cfg.Top)
	}
	here := vector32(m.Position)
	if way := pullDistance(here, dest); way < cfg.Slow {
		exit := pullLength(pullExit(cfg, v))
		speed = f32(f32(f32(way/cfg.Slow)*f32(speed-exit)) + exit)
	}
	m.Velocity = add32(sub3(v, scale32(dir, along)), scale32(dir, speed))
	if f32(dt*dot3(dir, m.Velocity)) >= pullDistance(here, dest) {
		d := sub3(dest, here)
		land := [3]float64{f32(d[0] / dt), f32(d[1] / dt), f32(d[2] / dt)}
		m.Velocity = add32(pullExit(cfg, sub3(m.Velocity, land)), land)
		m.pull.block.Status = PullLanding
	}
}

// pullEnds is the end tests: on the destination (within sqrt(1.19e-5)) or after a landing step the velocity becomes
// its exit velocity and the status 4; a step that made the progress distance from the progress point makes it anew; once the
// steps without progress reach the stuck time the pull arrives within the progress distance and stops (the status 2, the
// velocity as it is) beyond it. It reports whether the pull ended (no bleed or speed this step).
func (m *Mover) pullEnds(h *pullEntry, dest [3]float64) bool {
	b := &m.pull.block
	if m.pullGroundLost(h, dest) {
		b.Status = PullStopped
		return true
	}
	here := vector32(m.Position)
	d := sub3(dest, here)
	away := dot3(d, d)
	progress := f32(h.cfg.Progress * h.cfg.Progress)
	if !(away < pullNear || b.Status == PullLanding) {
		p := sub3(vector32(b.Progress), here)
		if dot3(p, p) >= progress {
			b.Progress, b.Count = m.Position, 0
			return false
		}
		b.Count++
		if f32(float64(b.Count)*m.pullDT()) < h.cfg.Stuck {
			return false
		}
		if !(away < progress) {
			b.Status = PullStopped
			return true
		}
	}
	m.Velocity = pullExit(h.cfg, vector32(m.Velocity))
	b.Status = PullArrived
	return true
}

// pullGroundLost reports whether the pull's destination, a fixed point (no Entity to follow: not a hook's, which follows
// Roadhog off a ledge), stood on a breakable prop when the pull was hung and has no ground under it now: the prop broke
// (StopOnLostGround). Only a prop: a point on the cart that rolled on, or on a made entity that expired (an ice wall's piece),
// keeps its flight, as Graviton Surge's, the grapple's or Swift Strike's to such a point flies on in the client, and so does a
// prop that moves (on a route or carrying riders: contacts.StaticShape.Prop is a prop that stands still, whose ground goes only
// when it breaks). Not the client's: its flight ends only at the destination or when it makes no
// progress, so a flight to a point whose ground broke away arrives in the air. That is Seismic Slam's onto one of Dorado's
// planters (definition 0x1233): the finder (0xB27 n15) puts #431 on the planter's top, the dive's PhysicsExplosion (n145, prop
// damage 30 over 2 m) breaks it 3 to 8 ticks before the MoveTo (n18) arrives, and the impact (n25: #59 = 3) played in the air,
// the body falling 1 m past it after (user: "slam cancels over breakable objects"). Stopped, the MoveTo takes its abort (n18's
// m_onAbortPlug), which the graph made for this: n127's MovementMod keeps the dive's anim and blast and starts the impact
// (n121) when the body lands (n123: #417), or stops the ability after 5 s (n119). INFERRED: no retail capture shows which; the
// owner's client, which has the planter whole until the server's break reaches it, predicts the arrival and is corrected (dz9
// runs 20261126-165703 and -181637: 2 movement rows at the abort). Off by default (bodyscript.EnvFlightLostGround `on` sets it):
// the user, 2026-12-07: "it shouldnt stop when the prop breaks".
func (m *Mover) pullGroundLost(h *pullEntry, dest [3]float64) bool {
	return m.StopOnLostGround && h.prop && !m.groundUnder(dest)
}

// groundUnder reports whether there is ground at the point's x and z a short way over or under it: the floor a ground
// finder's point stands on (its #431 sits up to 0.06 m under the surface it found). The map's ground is the probe's ray
// (World.Ground); a map object's (a breakable prop, a door) is a small sphere swept down against the objects there, the shapes
// the probe's disc meets.
func (m *Mover) groundUnder(point [3]float64) bool {
	if _, ok := m.world.Ground(point[0], point[2], point[1]+groundAbove, point[1]-groundBelow, m.category); ok {
		return true
	}
	_, ok := m.objectGroundUnder(point)
	return ok
}

// groundAbove and groundBelow are how far over and under a point groundUnder looks for its ground.
const groundAbove, groundBelow = 0.2, 0.4

// propUnder reports whether the map object groundUnder meets under the point is a breakable prop.
func (m *Mover) propUnder(point [3]float64) bool {
	hit, ok := m.objectGroundUnder(point)
	return ok && hit.Shape != nil && hit.Shape.Prop
}

// objectGroundUnder is groundUnder's sweep against the map objects at the point: the highest shape it meets.
func (m *Mover) objectGroundUnder(point [3]float64) (contacts.SweepHit, bool) {
	const radius = 0.05
	if m.objects == nil {
		return contacts.SweepHit{}, false
	}
	shapes := contacts.AppendObstacleShapes(nil, m.objects(point, groundAbove+groundBelow))
	if len(shapes) == 0 {
		return contacts.SweepHit{}, false
	}
	from, to := [3]float64{point[0], point[1] + groundAbove, point[2]}, [3]float64{point[0], point[1] - groundBelow, point[2]}
	return contacts.SceneSweepOver(m.world.Engine(), shapes, narrow(from), narrow(to), []contacts.V3{{}}, radius, m.category)
}

// pullAfterMove is the step after the move: a pull of the stopping graph whose way from the new place points against
// the configure's way has passed its destination and stops.
func (m *Mover) pullAfterMove() {
	h := m.pullLive()
	if h == nil || !h.cfg.StopPast || !m.pullOn() {
		return
	}
	if _, dir := m.pullWay(); dot3(vector32(h.cfg.Direction), dir) < 0 {
		m.pull.block.Status = PullStopped
	}
}

// pullExit is the exit velocity: the part along the body's up capped by CapUp, the rest by CapFlat, their sum by
// CapTotal; a part longer than its cap is scaled to it, and to nothing when it is within 1.19e-5.
func pullExit(cfg PullConfig, v [3]float64) [3]float64 {
	up := [3]float64{0, 1, 0}
	vertical := scale32(up, dot3(v, up))
	flat := sub3(v, vertical)
	vertical = pullCap(vertical, cfg.CapUp)
	flat = pullCap(flat, cfg.CapFlat)
	return pullCap(add32(flat, vertical), cfg.CapTotal)
}

// pullCap scales a vector longer than the cap to it (to nothing when it is within 1.19e-5).
func pullCap(v [3]float64, limit float64) [3]float64 {
	length := pullLength(v)
	switch {
	case !(length > limit):
		return v
	case length <= pullNear:
		return [3]float64{}
	}
	return scale32(v, f32(limit/length))
}

// pullLength is the length the modifier takes; 0 under 1.18e-36 squared.
func pullLength(v [3]float64) float64 {
	sq := dot3(v, v)
	if sq <= epsilonSq {
		return 0
	}
	return refinedLength(sq)
}

// pullDistance is the distance the modifier takes, as pullLength.
func pullDistance(a, b [3]float64) float64 { return pullLength(sub3(b, a)) }

// PullDirection is the configure's way from a place to a destination: the unit way, (0, 0, 1) when they are within 1.18e-36
// squared; and the way's length, from which the configure takes the top speed of a pull of a fixed duration.
func PullDirection(from, to [3]float64) (dir [3]float64, length float64) {
	d := sub3(vector32(to), vector32(from))
	sq := dot3(d, d)
	if sq < epsilonSq {
		return [3]float64{0, 0, 1}, -1
	}
	r := inverseLength(sq)
	return scale32(d, r), f32(r * sq)
}

// PullTop is the configure's top speed: the way over the duration when that is above 1.19e-4 s, else the speed; at least
// 1.19e-4 m/s.
func PullTop(speed, duration, way float64) float64 {
	top := speed
	if f32(duration) > pullMinSpeed {
		top = f32(way / f32(duration))
	}
	return max(f32(top), pullMinSpeed)
}

// vector32 rounds each lane of a vector to float32.
func vector32(a [3]float64) [3]float64 { return [3]float64{f32(a[0]), f32(a[1]), f32(a[2])} }

// add32 is a + b with each lane rounded to float32 (addps).
func add32(a, b [3]float64) [3]float64 {
	return [3]float64{f32(a[0] + b[0]), f32(a[1] + b[1]), f32(a[2] + b[2])}
}
