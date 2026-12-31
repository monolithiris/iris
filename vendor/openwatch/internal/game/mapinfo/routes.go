// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapinfo

import (
	"cmp"
	"slices"

	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/path"
	"openwatch/internal/guid"
)

// RoutesReply is the answer to map.routes.
type RoutesReply struct {
	Map    string  `json:"map"`
	Routes []Route `json:"routes"`
}

// Route is the way of a payload or of a moving platform (Kind), as points along it. Only a payload has stops.
type Route struct {
	Kind      string       `json:"kind"`
	Placeable int          `json:"placeable"`
	Points    [][3]float64 `json:"points"`
	Stops     []Stop       `json:"stops"`
}

// Stop is where a phase of a payload's route ends, by the object that ends it. End marks the route's last.
type Stop struct {
	Phase     int        `json:"phase"`
	Distance  float64    `json:"distance"`
	Letter    string     `json:"letter"`
	End       bool       `json:"end"`
	Placeable int        `json:"placeable"`
	Position  [3]float64 `json:"position"`
}

// Routes describes a map's payload routes, then those of its platforms.
func (s Source) Routes(mapGUID uint64) (RoutesReply, error) {
	first, ok := s.Graphs.FirstEntity(mapGUID)
	if !ok {
		return RoutesReply{}, ErrNoMap
	}
	reply := RoutesReply{Map: guid.Format(mapGUID), Routes: []Route{}}
	routes := s.Table.Routes()
	for _, p := range routes.Payloads(mapGUID) {
		if r, ok := routes.Payload(mapGUID, p); ok {
			reply.Routes = append(reply.Routes, Route{Kind: "payload", Placeable: p - first, Points: pointsOf(r.Path), Stops: s.stopsOf(mapGUID, first, r)})
		}
	}
	for _, f := range routes.Followers(mapGUID) {
		if r, _, ok := routes.FollowerRoute(mapGUID, f); ok {
			reply.Routes = append(reply.Routes, Route{Kind: "platform", Placeable: f - first, Points: pointsOf(r), Stops: []Stop{}})
		}
	}
	return reply, nil
}

// pointsPerSegment is how many points of each segment a reply draws, its start among them.
const pointsPerSegment = 8

// pointsOf samples a route for drawing: evenly within each segment, then its last point.
func pointsOf(r *path.Route) [][3]float64 {
	var points [][3]float64
	for k := range r.Segments() {
		from, length := r.SegmentEnd(k-1), r.SegmentLength(k)
		for i := range pointsPerSegment {
			points = append(points, poseAt(r, from+length*float32(i)/pointsPerSegment))
		}
	}
	return append(points, poseAt(r, r.Length()))
}

// poseAt is the point of a route at a distance along it, rounded for a reply.
func poseAt(r *path.Route, distance float32) [3]float64 {
	var wide [3]float64
	at, _, _ := r.Pose(distance)
	for axis, v := range at {
		wide[axis] = float64(v)
	}
	return place(wide)
}

// stopsOf lists where the phases of a payload's route end, nearest first. No mode is asked for, so a phase that two modes end at
// different objects is in the list twice.
func (s Source) stopsOf(mapGUID uint64, first int, r *mapobjs.Route) []Stop {
	distances := map[int][]float32{} // by the placeable that stands there
	for _, w := range r.Waypoints {
		distances[w.Placeable] = append(distances[w.Placeable], w.Distance)
	}
	stops := []Stop{}
	for _, o := range s.Table.Every(mapGUID) {
		for _, distance := range distances[o.Placeable] {
			for _, phase := range s.Table.PhasesEnded(o) {
				stops = append(stops, Stop{
					Phase:     phase,
					Distance:  round(float64(distance), 1e3),
					Letter:    letterOf(phase),
					Placeable: o.Placeable - first,
					Position:  poseAt(r.Path, distance),
				})
			}
		}
	}
	slices.SortStableFunc(stops, func(a, b Stop) int {
		return cmp.Or(cmp.Compare(a.Distance, b.Distance), cmp.Compare(a.Phase, b.Phase))
	})
	if n := len(stops); n > 0 {
		stops[n-1].End = true
	}
	return stops
}

// letterOf is the letter players call a checkpoint by.
func letterOf(phase int) string {
	if phase < 0 || phase > 25 {
		return "?"
	}
	return string(rune('A' + phase))
}
