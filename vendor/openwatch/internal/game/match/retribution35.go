// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"maps"
	"math"
	"strings"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// A spawn flight's vehicle (spawn_flight.go) is moved by the server along the two splines of its spawner marker, as below for a
// path state. INFERRED: the pacing (vehicleBrake into its stop, never under vehicleSlowest), its hold of vehicleAfter at the stop.
const (
	vehicleBrake   = 10.0 // m/s/s it slows by into its way's end and speeds up by out of its start
	vehicleSlowest = 2.0  // m/s it creeps the last metres at
	vehicleAfter   = 1.0  // seconds a spawn flight holds at its stop
)

// vehicle is a spawn flight on its way: its made body, its ways and how far along the one it is on.
type vehicle struct {
	entity   uint32
	body     uint64 // its entity definition
	spot     int
	way      []archives.Segment
	out      []archives.Segment
	speed    float64
	along    float64
	leaving  bool
	stopped  float64 // when it reached its stop (0: not yet)
	velocity [3]float64
}

// advanceVehicles moves the spawn flights along their ways; one that has come to its stop holds, then leaves, and is taken away
// at the end of its way out.
func (m *Match) advanceVehicles(vehicles []*vehicle, arrived func(*vehicle)) []*vehicle {
	dt := retailQuanta / 1e6
	kept := vehicles[:0]
	for _, v := range vehicles {
		e := m.madeSet().Get(v.entity)
		if e == nil || e.Died() { // shot down, or the set was cleared: its riders still come, where it was to stop
			if v.stopped == 0 {
				v.stopped = m.now
				arrived(v)
			}
			continue
		}
		way := v.way
		if v.leaving {
			way = v.out
		}
		length := archives.WayLength(way)
		reachedStop := false
		switch {
		case !v.leaving && v.stopped == 0:
			v.along = math.Min(length, v.along+dt*math.Min(v.speed, math.Max(vehicleSlowest, math.Sqrt(2*vehicleBrake*(length-v.along)))))
			if v.along >= length {
				v.stopped = m.now
				reachedStop = true
			}
		case !v.leaving:
			if m.now-v.stopped >= vehicleAfter {
				v.leaving, v.along = true, 0
			}
		default:
			v.along += dt * math.Min(v.speed, vehicleSlowest+vehicleBrake*v.along/v.speed)
			if v.along >= length {
				m.madeSet().DestroyEntity(0, v.entity)
				continue
			}
		}
		at, dir := archives.WayAt(way, v.along)
		before := e.Position
		yaw := e.Yaw
		if dir[0] != 0 || dir[2] != 0 {
			yaw = math.Atan2(dir[0], dir[2])
		}
		m.madeSet().Put(v.entity, expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, yaw)
		v.velocity = [3]float64{(at[0] - before.X) / dt, (at[1] - before.Y) / dt, (at[2] - before.Z) / dt}
		if reachedStop {
			arrived(v)
		}
		kept = append(kept, v)
	}
	return kept
}

// vehicleMoving reports whether the made entity is a vehicle on the move, and its velocity: the clients get its record every tick.
func (m *Match) vehicleMoving(entity uint32) ([3]float64, bool) {
	if m.waves == nil {
		return [3]float64{}, false
	}
	for _, v := range m.waves.spawning.flights {
		if v.entity == entity && (v.leaving || v.stopped == 0) {
			return v.velocity, true
		}
	}
	for _, mv := range m.waves.movers {
		if mv.entity == entity && mv.leg != legNone && !mv.done {
			return mv.velocity, true
		}
	}
	return [3]float64{}, false
}

// isVehicle reports whether the made entity is a vehicle: a spawn flight's, or one whose path state the server moves.
func (m *Match) isVehicle(entity uint32) bool {
	if m.waves == nil {
		return false
	}
	for _, v := range m.waves.spawning.flights {
		if v.entity == entity {
			return true
		}
	}
	for _, mv := range m.waves.movers {
		if mv.entity == entity && mv.leg != legNone {
			return true
		}
	}
	return false
}

// The vehicles' path state (PLAN-2 step 4.5; specs research B4, B4b). STUStatescriptStateDropshipMover is a plain state in the
// client (nodes.DropshipPulses), so the server moves the vehicle. DATA: the gunship's 0x11E0 n15 follows m_approachSpline
// (global #13777) and m_retreatSpline (#13778) at m_speed (#1002, which n61 raises by half below a quarter of its health), both
// written by the spawn location's 0x1412 from its overrides (0x35D1, 0x35D2, 0x3EA); the boat's spot graph 0x13A8 follows its
// m_approachSpline (#13255, the override 0x33C7) at #1002 (0x3EA). A spline names a map waypoint (STUWaypointInstanceData), the
// first of a chain of cubic stretches. A pulse into m_startApproach (0x11E0 n17 at #13043 0x32F5; 0x13A8 once its passengers are
// made) starts the way in from the spline's first point, one into m_startRetreat (n18 at 0x32F8) the way out; at each way's end
// the state follows m_onFinishedApproach (0x11E0 n7: #13043 0x32F7, the hover; 0x13A8: its passengers' 0x144D) or
// m_onFinishedRetreat (0x11E0 n88: what stands within 5 m, its possessor and itself destroyed), and m_onNearDestination once it
// is m_onNearDestinationDistance from the way's end. It writes the outputs a node binds: m_out_DistanceToFinalDestination (the
// way's length left), m_out_OnApproachOrDropoff (true from the way in's start until the way out's: 0x11E0 n86 shows its dust
// 0x235F under 30 m of the hover only then), m_out_CurrentSpeed and m_out_Acceleration (0x13A8 binds #14239, which its data flows
// n21/n22 read) and m_out_TurnValue (the yaw's change, radians a second). INFERRED, no client code and no field for them (B4:
// absent, once): the pacing (vehicleBrake into the way's end and out of its start, never under vehicleSlowest), the vehicle put
// at the spline's first point as the way in starts, its facing along the way, the meanings of m_out_OnApproachOrDropoff and
// m_out_TurnValue; m_bankScale, m_pitchScale, m_breathingScale and m_rotationRate are not read (the vehicle stays level).

// The legs of a path state's way.
const (
	legNone = iota
	legIn
	legOut
)

// moverKey names a path state's activation on its entity: two gunships' graphs give theirs the same numbers.
type moverKey struct {
	entity uint32
	activation
}

// pathMover is a path state's activation and the way the server moves its entity along.
type pathMover struct {
	state              *runtime.State
	entity             uint32
	approach, retreat  int // the input pulses taken
	leg                int
	way                []archives.Segment
	along, speed       float64
	near, done, warned bool
	velocity           [3]float64
}

// stepPathMovers moves the made entities whose path states are on along their ways (the rules above).
func (m *Match) stepPathMovers(w *waveRun) {
	on := map[moverKey]bool{}
	for e := range m.madeSet().Each() {
		comp := e.Component()
		if comp == nil || e.Gone() || e.Died() {
			continue
		}
		for _, s := range comp.StatesOf(vehiclePathNode) {
			if !s.Active {
				continue
			}
			key := moverKey{e.ID, activationOf(s)}
			on[key] = true
			mv := w.movers[key]
			if mv == nil {
				if w.movers == nil {
					w.movers = map[moverKey]*pathMover{}
				}
				mv = &pathMover{state: s, entity: e.ID}
				w.movers[key] = mv
			}
			m.stepPathMover(mv)
		}
	}
	maps.DeleteFunc(w.movers, func(k moverKey, _ *pathMover) bool { return !on[k] })
}

// stepPathMover starts a leg on a new pulse and moves the entity along the leg's way for the tick.
func (m *Match) stepPathMover(mv *pathMover) {
	s := mv.state
	approach, retreat, _ := nodes.DropshipPulses(s)
	switch {
	case retreat > mv.retreat:
		mv.approach, mv.retreat = approach, retreat
		m.startLeg(mv, legOut, "m_retreatSpline")
	case approach > mv.approach:
		mv.approach = approach
		m.startLeg(mv, legIn, "m_approachSpline")
	}
	nodes.WriteSpawnOutput(s, "m_out_OnApproachOrDropoff", mv.leg == legIn)
	if mv.leg == legNone || mv.done {
		mv.velocity = [3]float64{}
		return
	}
	dt := retailQuanta / 1e6
	length := archives.WayLength(mv.way)
	speed := expr.Float(s.EvalField("m_speed", false))
	room := length - mv.along // the way left to brake in
	if mv.leg == legOut {
		room = mv.along // the way run to speed up in
	}
	pace := math.Min(speed, math.Max(vehicleSlowest, math.Sqrt(2*vehicleBrake*room)))
	mv.along = math.Min(length, mv.along+dt*pace)
	at, dir := archives.WayAt(mv.way, mv.along)
	e := m.madeSet().Get(mv.entity)
	yaw := e.Yaw
	if dir[0] != 0 || dir[2] != 0 {
		yaw = math.Atan2(dir[0], dir[2])
	}
	nodes.WriteSpawnOutput(s, "m_out_CurrentSpeed", pace)
	nodes.WriteSpawnOutput(s, "m_out_Acceleration", (pace-mv.speed)/dt)
	nodes.WriteSpawnOutput(s, "m_out_TurnValue", math.Remainder(yaw-e.Yaw, 2*math.Pi)/dt)
	mv.speed = pace
	before := e.Position
	m.madeSet().Put(mv.entity, expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, yaw)
	mv.velocity = [3]float64{(at[0] - before.X) / dt, (at[1] - before.Y) / dt, (at[2] - before.Z) / dt}
	left := length - mv.along
	nodes.WriteSpawnOutput(s, "m_out_DistanceToFinalDestination", left)
	if !mv.near && left <= expr.Float(s.EvalField("m_onNearDestinationDistance", false)) {
		mv.near = true
		s.Inst.Follow(s.Node, "m_onNearDestination", s)
	}
	if mv.along >= length {
		mv.done = true
		end := stuname.M_onFinishedApproach
		if mv.leg == legOut {
			end = "m_onFinishedRetreat"
		}
		m.logf("made entity %08X is at the end of its way %s", mv.entity, map[int]string{legIn: "in", legOut: "out"}[mv.leg])
		s.Inst.Follow(s.Node, end, s)
	}
}

// startLeg starts a leg on the way the spline field names; with no way the leg does not start (warned of once).
func (m *Match) startLeg(mv *pathMover, leg int, field string) {
	way := m.splineWay(mv.state.EvalField(field, false))
	if len(way) == 0 {
		if !mv.warned {
			mv.warned = true
			m.warnf("made entity %08X: its path state's %s names no way of the map", mv.entity, field)
		}
		return
	}
	mv.leg, mv.way, mv.along, mv.speed, mv.near, mv.done = leg, way, 0, 0, false, false
	if leg == legIn {
		at, dir := archives.WayAt(way, 0)
		m.madeSet().Put(mv.entity, expr.Vec3{X: at[0], Y: at[1], Z: at[2]}, math.Atan2(dir[0], dir[2]))
	}
	m.logf("made entity %08X sets out on its way %s (%.0f m)", mv.entity, map[int]string{legIn: "in", legOut: "out"}[leg], archives.WayLength(way))
}

// splineWay is the way from the map waypoint a spline value names (an entity of the map's placeables) to the end of its chain, read
// from the waypoints' STUWaypointInstanceData (m_coeffA..m_coeffD: the stretch to m_nextWaypoint is D + C t + B t^2 + A t^3, as
// archives.Segment and the routes read it, spawnFlightWay); nil for none. The map's routes (props.Routes) hold only the chains a
// vehicle spawner, payload or follower starts, not those a spawn location's scripts name.
func (m *Match) splineWay(v expr.Value) []archives.Segment {
	first, ok := m.deps.Graphs.FirstEntity(m.maps.MapGUID)
	id := expr.ToEntity(v)
	if !ok || !expr.ValidEntity(id) {
		return nil
	}
	points := map[string]data.Object{}
	var at string
	for _, p := range m.deps.Graphs.AIPlaceables(m.maps.MapGUID) {
		if w := p.Instances[waypointClass]; w != nil {
			points[strings.ToLower(p.UUID)] = w
			if p.Index == int(id&0x7FFFFFFF)-first {
				at = strings.ToLower(p.UUID)
			}
		}
	}
	vec := func(v any) [3]float64 {
		o := data.Obj(v)
		return [3]float64{data.Float(o["X"]), data.Float(o["Y"]), data.Float(o["Z"])}
	}
	var way []archives.Segment
	for w := points[at]; w != nil; w = points[at] {
		delete(points, at)
		at = strings.ToLower(data.Str(data.Obj(w["m_nextWaypoint"])["Value"]))
		if points[at] == nil {
			break
		}
		way = append(way, archives.Segment{At: vec(w["m_coeffD"]), B: vec(w["m_coeffC"]), A: vec(w["m_coeffB"]), C: vec(w["m_coeffA"])})
	}
	return way
}
