// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// A spectator's camera flies to a static camera through graph 0D08: on 0x6D4 (0D04's Static Camera key, 0D04 n24) n5
// STUStatescriptActionGetFlightPathToPosition writes the path #375 from the view target's place to the camera's (#1629) while
// #8673 holds (055A n110 sets it, button 116's n99 clears it while held); with one point or none n6 n20 n7 put the camera
// there at once (a MovementMod's place operation), else n27 adds the goal and n4 begins n2
// STUStatescriptStateGenerateMoveToFollowFlightPath, which moves it along the points through n1
// STUStatescriptStateSetMoverPosition and ends n4 when it arrives (n12, n8). The path class has no client code (no on
// either build): only the game server computed it, and n2 hands #375 on. The server places its view of the camera by these
// classes through a world that keeps the camera's place (MoverPlacer); a body's world places no mover with them.

// MoverPlacer is a world that puts an entity's mover at a position: STUStatescriptStateSetMoverPosition and a MovementMod's
// place operation (kind 0). It reports whether it did; a world that does not leaves the move to the client.
type MoverPlacer interface {
	PlaceMover(entity uint32, at expr.Vec3) bool
}

// FlightPather is a world that knows a flight path from start to goal (STUStatescriptActionGetFlightPathToPosition); false
// for none.
type FlightPather interface {
	FlightPath(start, goal expr.Vec3) (expr.Array, bool)
}

// SelfSpectator is a world whose spectator's view goes to its own camera (STUStatescriptActionSpectateSelf); it reports whether
// the entity is such a camera.
type SelfSpectator interface {
	SpectateSelf(entity uint32) bool
}

const (
	spectateSelfClass     = "STUStatescriptActionSpectateSelf"
	setMoverPositionClass = "STUStatescriptStateSetMoverPosition"
	followFlightPathClass = "STUStatescriptStateGenerateMoveToFollowFlightPath"
	flightPathClass       = "STUStatescriptActionGetFlightPathToPosition"
)

func registerFlight(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &setMoverPosition{Base: runtime.Base{State: s}} }, setMoverPositionClass)
	r.State(func(s *runtime.State) runtime.Hooks { return &followFlightPath{Base: runtime.Base{State: s}} }, followFlightPathClass)
	r.Handler(flightPath, flightPathClass)
	r.Handler(spectateSelf, spectateSelfClass)
}

// spectateSelf is "Set a switch" STUStatescriptActionSpectateSelf: its execute
// takes the local player's spectator component and hands its callback the local player's own entity (no-op
// without a local player), then follows m_outPlug. The spectator's view target is the server's (component
// 44, showWatched), so the server's camera script does the same on its side: the spectator watches its own camera, the free
// cam. 055A's entry runs it for an omniscient spectator (n36 -> n53), so a spectator starts in the free cam; 0D08 n15 runs it
// after a static camera's flight. A world with no spectator (a body's) changes nothing.
func spectateSelf(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if s, ok := inst.Comp.World.(SelfSpectator); ok {
		s.SpectateSelf(inst.Comp.Entity)
	}
	inst.Follow(node, "m_outPlug", caller)
	return true
}

// setMoverPosition puts its entity's mover at m_position while it is on (a child of the mover-modifier states' base, which the
// client's mover runs every frame: INFERRED from that base and m_updateVel, the state's update is not read). 055A n79 holds a
// following camera at the watched body's head, 0D08 n1 moves a flying one by the offset n2 writes.
type setMoverPosition struct{ runtime.Base }

func (s *setMoverPosition) OnEnter() {
	s.place()
	s.Ticks()
}

func (s *setMoverPosition) Tick() { s.place() }

func (s *setMoverPosition) place() {
	placer, ok := s.Inst.Comp.World.(MoverPlacer)
	if !ok || !s.Active {
		return
	}
	if at, ok := s.EvalField("m_position", false).(expr.Vec3); ok {
		placer.PlaceMover(s.Inst.Comp.Entity, at)
	}
}

// followFlightPath moves along the points m_positions at m_speed metres a second from the place of m_currentPosition: each
// update it writes m_out_moveOffset, the step from that place (: m_speed at or below 0 asks an abort; the rest
// of its update, 0xbd8 bytes of stack, is not read), and it finishes when the place is within m_arrivalRadius of the last
// point (INFERRED from the field; m_stuckSpeedRatio and m_raycastRadius are the client mover's, which can be held up: the
// server's place is not).
type followFlightPath struct {
	runtime.Base
	next, last int
}

func (f *followFlightPath) OnEnter() {
	f.next, f.last = 0, f.Now()
	f.Ticks()
}

func (f *followFlightPath) Tick() {
	if !f.Active {
		return
	}
	dt := float64(f.Now()-f.last) / 1000
	f.last = f.Now()
	speed := expr.Float(f.EvalField("m_speed", false))
	if speed <= 0 {
		f.Request(runtime.Abort, 0)
		return
	}
	var points []expr.Vec3
	if list, ok := f.EvalFieldRef("m_positions", false).(expr.Array); ok { // a list: read whole
		for _, v := range list {
			if p, ok := v.(expr.Vec3); ok {
				points = append(points, p)
			}
		}
	}
	at := f.Inst.Comp.World.Position(expr.ToEntity(f.EvalField("m_currentPosition", false)))
	if len(points) == 0 || distance(at, points[len(points)-1]) <= expr.Float(f.EvalField("m_arrivalRadius", false)) {
		f.RequestFinish(0)
		return
	}
	to := at
	for step := speed * dt; step > 0 && f.next < len(points); {
		p := points[f.next]
		d := distance(to, p)
		if d <= step {
			to, step = p, step-d
			f.next++
			continue
		}
		k := step / d
		to = expr.Vec3{X: to.X + (p.X-to.X)*k, Y: to.Y + (p.Y-to.Y)*k, Z: to.Z + (p.Z-to.Z)*k}
		step = 0
	}
	offset := expr.Vec3{X: expr.F32(to.X - at.X), Y: expr.F32(to.Y - at.Y), Z: expr.F32(to.Z - at.Z)}
	store(f.Inst, f.Field("m_out_moveOffset"), offset, nil, nil)
}

// Payload is the codec's m_index (none+u16): the point the follower heads for.
func (f *followFlightPath) Payload() runtime.Payload { return runtime.Payload{"m_index": f.next} }

// flightPath is STUStatescriptActionGetFlightPathToPosition: m_out_List gets the world's flight path from m_startPosition to
// m_goalPosition, an empty list without one; then m_outPlug.
func flightPath(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	path := expr.Array{}
	if pather, ok := inst.Comp.World.(FlightPather); ok {
		start, okStart := inst.Evaluate(node.Fields["m_startPosition"], caller).(expr.Vec3)
		goal, okGoal := inst.Evaluate(node.Fields["m_goalPosition"], caller).(expr.Vec3)
		if okStart && okGoal {
			if points, found := pather.FlightPath(start, goal); found {
				path = points
			}
		}
	}
	store(inst, node.Fields["m_out_List"], path, nil, nil)
	inst.Follow(node, "m_outPlug", caller)
	return true
}
