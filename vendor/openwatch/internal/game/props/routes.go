// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"fmt"

	"openwatch/internal/game/stu/stuname"
)

// The movement data of a placeable's instance data. A route is a chain of waypoints (STUWaypointInstanceData): each holds the cubic
// of the segment that leaves it, A s^3 + B s^2 + C s + D for s in [0, 1] (the editor bakes the power basis), and the UUID of the
// next waypoint. A path follower (a moving platform, STUUnsynchronizedMoverComponentInstanceData holding an STUUnsynchronizedSplineMover) names its start waypoint and a speed;
// a payload (STUParametricMovementComponentInstanceData) names the waypoint it starts at. Layouts from the 1.74 client
// ; the fields not named here are not read.
const (
	waypointInstance       = stuname.STUWaypointInstanceDataHash                     // STUWaypointInstanceData, 0xB0 bytes
	holderInstance         = stuname.STUUnsynchronizedMoverComponentInstanceDataHash // STUUnsynchronizedMoverComponentInstanceData: holds the follower
	followerClass          = stuname.STUUnsynchronizedSplineMoverHash                // STUUnsynchronizedSplineMover, at +0x10 of the holder
	payloadInstance        = stuname.STUParametricMovementComponentInstanceDataHash  // STUParametricMovementComponentInstanceData
	vehicleSpawnerInstance = 0x6D2C12D8                                              // STUAIVehicleSpawnerSystemInstanceData
)

// UUID is a placeable's name in its map.
type UUID [16]byte

// Zero reports whether the UUID is the zero one (none).
func (u UUID) Zero() bool { return u == UUID{} }

// Waypoint is a waypoint of a route: its segment's coefficients (x, y, z; the fourth lanes are not read), the next and previous
// waypoints, and the segment's length as the editor stored it.
type Waypoint struct {
	A, B, C, D Vec
	Next, Prev UUID
	Length     float32
}

// Follower is a path follower: where it starts, how fast it goes (m/s), the mode (0 laps counted, 1 once, 2 loop, 3 ping-pong), the
// start offset (a fraction of the route's length), the pause (s) and whether it turns along the route.
type Follower struct {
	Start  UUID
	Speed  float32
	Mode   int
	Offset float32
	Pause  float32
	Orient bool
}

// Payload is a payload's movement data: the waypoint it starts at, and whether it turns along the route.
type Payload struct {
	Destination UUID
	Orient      bool
}

// VehicleSpawner is the map instance data of a vehicle drop-off marker.
type VehicleSpawner struct {
	Intro, Outro UUID
	Type         uint32
}

// routesOf reads the movement data of the placeable whose body starts at body into p; a layout this does not know leaves it as
// it was.
func routesOf(data []byte, body int, p *Placeable) {
	defer func() { _ = recover() }()
	for k, n := 0, int(u32(data, body+64)); k < n; k++ {
		entry := body + 112 + 8*k
		blob := entry + int(u32(data, entry+4))
		if blob+12 > len(data) || string(data[blob:blob+4]) != "DUTS" {
			continue
		}
		inst := blob + int(u32(data, blob+8))
		switch u32(data, inst) {
		case vehicleSpawnerInstance:
			if inst+44 <= len(data) {
				p.VehicleSpawner = &VehicleSpawner{Intro: UUID(data[inst+8 : inst+24]),
					Outro: UUID(data[inst+24 : inst+40]), Type: u32(data, inst+40)}
			}
		case waypointInstance:
			if inst+0xB0 <= len(data) {
				p.Waypoint = &Waypoint{
					A: vec3(data, inst+0x10), B: vec3(data, inst+0x20), C: vec3(data, inst+0x30), D: vec3(data, inst+0x40),
					Next: UUID(data[inst+0x80 : inst+0x90]), Prev: UUID(data[inst+0x90 : inst+0xA0]), Length: f32at(data, inst+0xA0),
				}
			}
		case holderInstance:
			if u32(data, inst+0x10) == followerClass && inst+0x40 <= len(data) {
				f := inst + 0x10
				p.Follower = &Follower{
					Start: UUID(data[f+8 : f+24]), Speed: f32at(data, f+0x18), Mode: int(u32(data, f+0x1C)),
					Offset: f32at(data, f+0x20), Pause: f32at(data, f+0x24), Orient: data[f+0x28] != 0,
				}
			}
		case payloadInstance:
			if inst+0x40 <= len(data) {
				p.Payload = &Payload{Destination: UUID(data[inst+8 : inst+24]), Orient: data[inst+0x3C] != 0}
			}
		}
	}
}

func vec3(data []byte, at int) Vec { return Vec{f32at(data, at), f32at(data, at+4), f32at(data, at+8)} }

// RouteSet is the routes of a map as the graph cache keeps them (the JSON keys are the cache's). Everything is named by its flat
// placeable index, and a waypoint that several routes share is listed once.
type RouteSet struct {
	Waypoints       []RouteWaypoint       `json:"waypoints"`
	Payloads        []RoutePayload        `json:"payloads,omitempty"`
	Followers       []RouteFollower       `json:"followers,omitempty"`
	VehicleSpawners []RouteVehicleSpawner `json:"vehicleSpawners,omitempty"`
}

type RouteVehicleSpawner struct {
	Placeable int    `json:"placeable"`
	Intro     string `json:"intro"`
	Outro     string `json:"outro"`
	Type      uint32 `json:"type"`
}

// RouteWaypoint is a Waypoint with its own name, the next one's (empty: the route ends here) and the Y axis of its placeable.
type RouteWaypoint struct {
	Placeable int        `json:"placeable"`
	UUID      string     `json:"uuid"`
	Next      string     `json:"next,omitempty"`
	A         [3]float32 `json:"a"`
	B         [3]float32 `json:"b"`
	C         [3]float32 `json:"c"`
	D         [3]float32 `json:"d"`
	Up        [3]float32 `json:"up"`
}

// RoutePayload is a Payload, with the name of the waypoint it starts at.
type RoutePayload struct {
	Placeable int    `json:"placeable"`
	Start     string `json:"start"`
	Orient    bool   `json:"orient,omitempty"`
}

// RouteFollower is a Follower, with the name of the waypoint it starts at.
type RouteFollower struct {
	Placeable int     `json:"placeable"`
	Start     string  `json:"start"`
	Speed     float32 `json:"speed"`
	Mode      int     `json:"mode"`
	Offset    float32 `json:"offset,omitempty"`
	Pause     float32 `json:"pause,omitempty"`
	Orient    bool    `json:"orient,omitempty"`
}

// Text is the UUID as the graph cache writes it: 32 lower-case hex digits.
func (u UUID) Text() string { return fmt.Sprintf("%x", u[:]) }

// upOf is the Y axis of a rotation (x, y, z, w).
func upOf(q Quat) [3]float32 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	return [3]float32{2 * (x*y - w*z), 1 - 2*(x*x+z*z), 2 * (y*z + w*x)}
}

// Routes is the routes of a map's placeables (EntityChunk), named with the
// map's first entity. It returns nil without a payload, follower or vehicle spawner.
func Routes(placeables []Placeable, firstEntity int) *RouteSet {
	byUUID := map[UUID]*Placeable{}
	for i := range placeables {
		byUUID[placeables[i].UUID] = &placeables[i]
	}
	r := &RouteSet{}
	listed := map[UUID]bool{}
	chain := func(start UUID) {
		for at := byUUID[start]; at != nil && at.Waypoint != nil && !listed[at.UUID]; at = byUUID[at.Waypoint.Next] {
			listed[at.UUID] = true
			w := at.Waypoint
			rec := RouteWaypoint{Placeable: at.Index + firstEntity, UUID: at.UUID.Text(), A: w.A, B: w.B, C: w.C, D: w.D, Up: upOf(at.Rotation)}
			if !w.Next.Zero() {
				rec.Next = w.Next.Text()
			}
			r.Waypoints = append(r.Waypoints, rec)
		}
	}
	for _, p := range placeables {
		if vehicle := p.VehicleSpawner; vehicle != nil {
			r.VehicleSpawners = append(r.VehicleSpawners, RouteVehicleSpawner{
				Placeable: p.Index + firstEntity, Intro: vehicle.Intro.Text(), Outro: vehicle.Outro.Text(), Type: vehicle.Type,
			})
			chain(vehicle.Intro)
			chain(vehicle.Outro)
		}
		switch {
		case p.Payload != nil:
			r.Payloads = append(r.Payloads, RoutePayload{Placeable: p.Index + firstEntity, Start: p.Payload.Destination.Text(), Orient: p.Payload.Orient})
			chain(p.Payload.Destination)
		case p.Follower != nil:
			f := p.Follower
			r.Followers = append(r.Followers, RouteFollower{
				Placeable: p.Index + firstEntity, Start: f.Start.Text(), Speed: f.Speed, Mode: f.Mode, Offset: f.Offset, Pause: f.Pause, Orient: f.Orient,
			})
			chain(f.Start)
		}
	}
	if len(r.Payloads) == 0 && len(r.Followers) == 0 && len(r.VehicleSpawners) == 0 {
		return nil
	}
	return r
}
