// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
)

// Spawn jobs resolve the marker's two splines from the map, then choose the
// vehicle body from the active ecology's matching vehicle type.
func (m *Match) launchSpawnFlight(w *waveRun, ecology graph.Record, place spawnJobPlace) *vehicle {
	routes := m.deps.Graphs.Routes(m.maps.MapGUID)
	if routes == nil || m.deps.Settings.NoMadeEntities {
		return nil
	}
	index := int(place.entity & 0x7FFFFFFF)
	i := slices.IndexFunc(routes.VehicleSpawners, func(s props.RouteVehicleSpawner) bool { return s.Placeable == index })
	if i < 0 {
		return nil
	}
	for _, f := range w.spawning.flights {
		if f.spot == index {
			return nil
		}
	}
	spawner := routes.VehicleSpawners[i]
	way, out := spawnFlightWay(routes, spawner.Intro), spawnFlightWay(routes, spawner.Outro)
	if len(way) == 0 || len(out) == 0 {
		return nil
	}
	var body uint64
	for _, raw := range data.Lst(ecology.Fields["m_vehicles"]) {
		entry := data.Obj(raw)
		if data.Int(entry["m_vehicleType"]) != int(spawner.Type) {
			continue
		}
		bundle, ok := m.deps.Graphs.Record(data.GUID(entry["m_vehicleBundle"]))
		if ok {
			hero := data.GUID(bundle.Fields["m_hero"])
			for id, definition := range m.deps.Graphs.Bodies() {
				if hero != 0 && definition.Hero == hero && (body == 0 || id < body) {
					body = id
				}
			}
		}
		break
	}
	if body == 0 {
		return nil
	}
	at, dir := archives.WayAt(way, 0)
	id, ok := m.madeSet().MakeEntity(nodes.Making{Plain: true, Definition: body, Position: expr.Vec3{X: at[0], Y: at[1], Z: at[2]},
		Facing: expr.Vec3{X: dir[0], Z: dir[2]}, HasFacing: true, Team: 1, HasTeam: true})
	if !ok {
		return nil
	}
	// The spline provides the path. Use the server's existing vehicle
	// movement policy with a reconstructed cruise speed.
	v := &vehicle{entity: id, body: body, spot: index, way: way, out: out, speed: 30}
	w.spawning.flights = append(w.spawning.flights, v)
	return v
}

func spawnFlightWay(routes *props.RouteSet, start string) []archives.Segment {
	points := make(map[string]props.RouteWaypoint, len(routes.Waypoints))
	for _, point := range routes.Waypoints {
		points[point.UUID] = point
	}
	var way []archives.Segment
	for point, ok := points[start]; ok && point.Next != ""; point, ok = points[point.Next] {
		delete(points, point.UUID)
		if _, ok := points[point.Next]; !ok {
			return nil
		}
		v := func(p [3]float32) [3]float64 { return [3]float64{float64(p[0]), float64(p[1]), float64(p[2])} }
		way = append(way, archives.Segment{At: v(point.D), B: v(point.C), A: v(point.B), C: v(point.A)})
	}
	return way
}

// landLift is how far above the ground found a rider is put down: a mover put at the floor's surface itself falls through it.
const landLift = 0.1

// flightRider is a unit a spawn flight carries: its made body, its seat aboard (archives.Seats) and where the flight was to put it.
type flightRider struct {
	body        uint32
	seat, place [3]float64
}

// cancelSpawnFlight removes a flight the graph destroys before it can unload.
func (m *Match) cancelSpawnFlight(w *waveRun, owner, entity uint32) {
	r := &w.spawning
	i := slices.IndexFunc(r.flights, func(v *vehicle) bool { return v.entity == entity })
	if i < 0 {
		return
	}
	flight := r.flights[i]
	riders := r.flightRiders[flight]
	r.flights = slices.Delete(r.flights, i, i+1)
	delete(r.flightRiders, flight)
	for _, rider := range riders {
		m.made.DestroyEntity(owner, rider.body)
	}
}

// boardSpawnFlight puts a unit the flight carries at its seat; it rides there until the flight stops (stepSpawnFlights).
func (m *Match) boardSpawnFlight(w *waveRun, v *vehicle, body uint32, index int, place [3]float64) {
	if w.spawning.flightRiders == nil {
		w.spawning.flightRiders = make(map[*vehicle][]flightRider)
	}
	rider := flightRider{body: body, seat: seatOf(v, index), place: place}
	w.spawning.flightRiders[v] = append(w.spawning.flightRiders[v], rider)
	m.seatSpawned(v, rider)
}

// seatSpawned keeps a rider at its seat where the vehicle is now, facing as the vehicle does.
func (m *Match) seatSpawned(v *vehicle, rider flightRider) {
	ride, e := m.madeSet().Get(v.entity), m.made.Get(rider.body)
	if ride == nil || e == nil || e.Died() {
		return
	}
	deg := ride.Yaw * 180 / math.Pi
	m.putSpawned(e, addVec([3]float64{ride.Position.X, ride.Position.Y, ride.Position.Z}, turned(rider.seat, deg)), deg)
}

// stepSpawnFlights moves the spawn flights and their riders; at its stop a flight lets its riders down onto the ground under
// their seats (the gunship's rope foot), else at the place the request chose, where their graphs take them on.
// INFERRED (U11): the drop is the vehicle's own graphs' (0x11E0's ropes), which the server does not run for a spawn flight.
func (m *Match) stepSpawnFlights(w *waveRun) {
	r := &w.spawning
	r.flights = m.advanceVehicles(r.flights, func(v *vehicle) {
		m.vehicleArrived(v)
		for _, rider := range r.flightRiders[v] {
			e := m.made.Get(rider.body)
			if e == nil || e.Died() {
				continue
			}
			// as alight does for a passenger: the ground under its seat, else the request's place; then the nearest ground with
			// room to stand
			to := rider.place
			if world := m.collisionWorld(); world != nil {
				if g, ok := world.Ground(e.Position.X, e.Position.Z, e.Position.Y+0.1, e.Position.Y-100, collision.Mover); ok {
					to = [3]float64{e.Position.X, g.Y, e.Position.Z}
				}
				if !(m.safeGround(to) && roomAt(world, to)) {
					if at, ok := m.standing(to, 1, standReach); ok {
						to = at
					}
				}
			}
			to[1] += landLift // clear of the floor's surface, which the mover falls through from within
			m.putSpawned(e, to, e.Yaw*180/math.Pi)
		}
		delete(r.flightRiders, v)
	})
	for v, riders := range r.flightRiders {
		for _, rider := range riders {
			m.seatSpawned(v, rider)
		}
	}
}
