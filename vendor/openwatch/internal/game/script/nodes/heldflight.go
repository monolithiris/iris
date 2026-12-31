// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// The held flight of a MoveTo, after commit c6a7e5c6 (nodes/motion.go), read again in the 1.74 client.
// The body's mover flies every MoveTo (mover/pull.go) through a world that holds flights (FlightHolder); m_robustDstResolve only decides
// whether the destination is capsule-cast (two of the install's 15 MoveTo nodes set it: graph 0x5A pos 2, the grappling hook's
// pull, and graph 0x1DB pos 4, a dash to a cast point). A MoveTo on a world that holds none (a body run without its mover, a
// bot's) runs as before (moveTo's own steps, World.MoveToward).
//
// CODE, the state's enter: with the body's mover found (: the decrypted component pointer; none: the enter does
// nothing more) it evaluates the point m_destinationPos and the normal m_destinationNorm; when
// m_destinationEntity (+0x108) names an entity it puts the point through the entity's matrix and turns the
// normal by it; it works out the capsule's offset and calls the
// cast with m_robustDstResolve as its last argument: with the flag it
// casts the capsule from the point toward the moved point (mover.CastCapsule), whose end is the destination; without it it
// returns the point it was given, not the moved one. It refuses a destination
// behind the body when the point is within nodes.moveto.refuse_near of it (which the point itself never is: its dot is a square),
// and otherwise hangs the modifier whether or not the flag is set; the configure
// passes the flag to its cast the same way. movement-abilities.md "StateMoveTo" reads it so.
// HYPOTHESIS (gap-ability-movement): the entity's frame is its place and turn, not its bone's (m_destinationBone, +0x110, is not read here; the hook's
// pull names one), refuted by a recorded pull to a turned bone whose destination differs.

// HeldFlight is what the configure of a MoveTo that holds the body evaluates for the mover's modifier (mover.PullConfig,
// which takes From, Speed and Duration into the way and the top speed as the configure does): the destination; the body's place
// at the configure; m_speed and m_fixedDuration; m_accel, m_decelDistance, m_durationUntilGoingPerfectlyStraight, m_stuckRadius, m_stuckTimeout (the client's defaults
// when the node leaves one out: expr.Names.MoveTo); the exit caps m_maxHorizSpeedOnEnd, m_maxVertSpeedOnEnd, m_maxTotalSpeedOnEnd; m_enforceEndSpeedOnAbort; and whether the
// state's graph is the one whose flight stops past its destination.
type HeldFlight struct {
	Destination, From                                      expr.Vec3
	Speed, Duration, Accel, Slow, Lateral, Progress, Stuck float64
	CapFlat, CapUp, CapTotal                               float64
	ExitOnDrop, StopPast                                   bool
	// IgnoreBackwards is m_ignoreBackwardsVelocity (mover.PullConfig.IgnoreBackwards).
	IgnoreBackwards bool
	// Entity is m_destinationEntity where the world frames it (0: none) and Local the point m_destinationPos in its frame: the mover
	// takes the destination there again each step (mover.PullConfig.Entity). None for a capsule-cast destination.
	Entity uint32
	Local  expr.Vec3
}

// The statuses of a held flight the state's update ends on: stopped (the abort) and arrived (finished).
const (
	flightStopped = 2
	flightArrived = 4
)

// FlightHolder is a world whose mover flies the held flight of a MoveTo (the client's mover modifier class 1): HoldFlight gives it
// the flight the state's activation key names (nil: the state let go of it; the mover hangs and drops the modifier from the next
// tick on), FlightStatus is the status of that flight's block (0 while it is not hung). FliesHeld says the world has a mover that
// flies them now (a body run without its mover, a bot's, has none: its MoveTo runs as before).
type FlightHolder interface {
	HoldFlight(key [3]int, flight *HeldFlight)
	FlightStatus(key [3]int) int
	FliesHeld() bool
}

// FlightPeeker is a FlightHolder that can look ahead at a held flight: how many frames on the flight the key names arrives
// (mover.PullFramesLeft); false when it is not flying or arrives no sooner than the look-ahead.
type FlightPeeker interface {
	FlightFramesLeft(key [3]int) (int, bool)
}

// FramesLeft is how many frames after the last one the flight stepped in its arrival comes: the frame whose step arrives and
// ends the state (FlightPeeker). False while the flight is not held (not hung yet, or no mover flies it) or when its
// destination moves (m_updateContinuously: configured again every frame). After glorp-doom's moveTo.FramesLeft (driver deltaBuild.landing).
func (m *moveTo) FramesLeft() (int, bool) {
	peeker, ok := m.Inst.Comp.World.(FlightPeeker)
	if !m.Active || !m.held.on || !ok || m.Field("m_updateContinuously") != nil && expr.Truthy(m.EvalField("m_updateContinuously", false)) {
		return 0, false
	}
	return peeker.FlightFramesLeft(m.flightKey())
}

// Capsuled is a world that knows its body's capsule: how far moves a point off a surface of a normal, and the client's
// cast of the capsule through the map; false: it does not know, and the point is the destination.
type Capsuled interface {
	CapsuleOffset(normal expr.Vec3) (expr.Vec3, bool)
	CastCapsuleTo(from, to expr.Vec3) (expr.Vec3, bool)
}

// heldMove is a MoveTo's held flight: on while the mover flies it, the frame the state began in (the modifier hangs from the next)
// and the flight last given.
type heldMove struct {
	on         bool
	beganFrame int
	flight     HeldFlight
}

// enterHeld is the enter of a MoveTo on a world that holds flights: it gives the mover the flight to the destination, or refuses
// it. False: the world holds no flights (or the node has no point), and the MoveTo's own enter runs.
func (m *moveTo) enterHeld() bool {
	m.held.on = false
	holder, holds := m.Inst.Comp.World.(FlightHolder)
	if !holds || !holder.FliesHeld() {
		return false
	}
	point, refused, ok := m.heldDestination()
	if !ok {
		return false
	}
	m.last = m.Now()
	m.held = heldMove{on: true, beganFrame: m.Inst.Comp.Frame}
	if refused {
		m.held.on = false
		m.Request(runtime.Abort, 0)
		return true
	}
	m.held.flight = m.configureFlight(point)
	holder.HoldFlight(m.flightKey(), &m.held.flight)
	m.Ticks()
	return true
}

// heldDestination is the destination of the flight and whether the enter refuses it; false when the node gives no point. Without
// m_robustDstResolve the destination is the point (framed by m_destinationEntity), which is never refused.
func (m *moveTo) heldDestination() (dest expr.Vec3, refused, ok bool) {
	point, isVec := m.EvalField("m_destinationPos", true).(expr.Vec3)
	if !isVec {
		return expr.Vec3{}, false, false
	}
	normal, _ := m.EvalField("m_destinationNorm", true).(expr.Vec3)
	if frame, framed := m.destinationFrame(); framed {
		point, normal = frame.ToWorld(point), frame.TurnToWorld(normal)
	}
	world, capsuled := m.Inst.Comp.World.(Capsuled)
	if !capsuled || !m.castsDestination() {
		return point, false, true
	}
	offset, known := world.CapsuleOffset(normal)
	if !known {
		return point, false, true
	}
	moved := expr.Vec3{X: expr.F32(point.X + offset.X), Y: expr.F32(point.Y + offset.Y), Z: expr.F32(point.Z + offset.Z)}
	dest = moved
	if cast, castOK := world.CastCapsuleTo(point, moved); castOK {
		dest = cast
	}
	here := m.Inst.Comp.World.Position(m.Inst.Comp.Entity)
	ahead := (dest.X-here.X)*(point.X-here.X) + (dest.Y-here.Y)*(point.Y-here.Y) + (dest.Z-here.Z)*(point.Z-here.Z)
	away := (point.X-here.X)*(point.X-here.X) + (point.Y-here.Y)*(point.Y-here.Y) + (point.Z-here.Z)*(point.Z-here.Z)
	near := m.Inst.Comp.Names().MoveTo().RefuseNear
	return dest, ahead < 0 && away < near*near, true
}

// castsDestination says the node sets m_robustDstResolve: its destination is capsule-cast.
func (m *moveTo) castsDestination() bool {
	return m.Field("m_robustDstResolve") != nil && expr.Truthy(m.EvalField("m_robustDstResolve", false))
}

// destinationFrame is the frame of the entity m_destinationEntity names, where the world knows it.
func (m *moveTo) destinationFrame() (expr.Frame, bool) {
	if m.Field("m_destinationEntity") == nil {
		return expr.Frame{}, false
	}
	entity := expr.ToEntity(m.EvalField("m_destinationEntity", true))
	framer, ok := m.Inst.Comp.World.(runtime.EntityFramer)
	if entity == 0 || !expr.ValidEntity(entity) || !ok {
		return expr.Frame{}, false
	}
	return framer.EntityFrame(entity)
}

// flightKey names the state's activation: its instance, its state and its begin counter.
func (m *moveTo) flightKey() [3]int { return [3]int{m.Inst.ID, m.State.Index, m.State.Counter} }

// configureFlight is the configure of the held flight to a destination, from the body's place now. Each field goes
// through the float evaluator, which answers the default for a field that is not there and the field's value, whatever
// it is, for one that is.
func (m *moveTo) configureFlight(dest expr.Vec3) HeldFlight {
	numbers := m.Inst.Comp.Names().MoveTo()
	number := func(name string, def float64) float64 {
		if m.Field(name) == nil {
			return def
		}
		return expr.Float(m.Evaluate(m.Field(name), true))
	}
	var entity uint32
	var local expr.Vec3
	if _, framed := m.destinationFrame(); framed && !m.castsDestination() {
		entity = expr.ToEntity(m.EvalField("m_destinationEntity", true))
		local, _ = m.EvalField("m_destinationPos", true).(expr.Vec3)
	}
	return HeldFlight{
		Destination: dest, From: m.Inst.Comp.World.Position(m.Inst.Comp.Entity), Entity: entity, Local: local,
		Speed: number("m_speed", 0), Duration: number("m_fixedDuration", 0), Accel: number("m_accel", 0),
		Slow: number("m_decelDistance", 0), Lateral: number("m_durationUntilGoingPerfectlyStraight", 0),
		Progress: number("m_stuckRadius", numbers.Progress), Stuck: number("m_stuckTimeout", numbers.Stuck),
		CapFlat: number("m_maxHorizSpeedOnEnd", numbers.Cap), CapUp: number("m_maxVertSpeedOnEnd", numbers.Cap), CapTotal: number("m_maxTotalSpeedOnEnd", numbers.Cap),
		ExitOnDrop:      m.Field("m_enforceEndSpeedOnAbort") != nil && expr.Truthy(m.EvalField("m_enforceEndSpeedOnAbort", false)),
		StopPast:        uint64(graph.GraphType)<<48|uint64(m.Inst.Graph.Index) == numbers.StopPastGraph,
		IgnoreBackwards: m.Field("m_ignoreBackwardsVelocity") != nil && expr.Truthy(m.EvalField("m_ignoreBackwardsVelocity", false)),
	}
}

// heldUpdate is the state's update of a held flight: it configures the modifier again when the destination moves
// and ends the state on the status the mover's step left (2: aborted, 4: finished), in
// the frame of that step.
func (m *moveTo) heldUpdate() {
	if m.Inst.Comp.Frame == m.held.beganFrame {
		return // the modifier hangs from the state's frame + 1
	}
	holder := m.Inst.Comp.World.(FlightHolder)
	if m.Field("m_updateContinuously") != nil && expr.Truthy(m.EvalField("m_updateContinuously", false)) {
		if dest, _, ok := m.heldDestination(); ok && dest != m.held.flight.Destination {
			m.held.flight = m.configureFlight(dest)
			holder.HoldFlight(m.flightKey(), &m.held.flight)
		}
	}
	switch holder.FlightStatus(m.flightKey()) {
	case flightStopped:
		m.Request(runtime.Abort, 0)
	case flightArrived:
		m.RequestFinish(0)
	}
}

// OnEnd lets the mover drop a held flight's modifier at the end's frame + 1, with the
// exit velocity when m_enforceEndSpeedOnAbort is set (mover/pull.go).
func (m *moveTo) OnEnd(bool) {
	if m.held.on {
		m.held.on = false
		m.Inst.Comp.World.(FlightHolder).HoldFlight(m.flightKey(), nil)
	}
}
