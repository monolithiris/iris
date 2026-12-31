// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"cmp"
	"maps"
	"slices"

	"openwatch/internal/game/path"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Routes are the ways things take over the maps: for each map the waypoints, payloads and path followers of its props.RouteSet, which
// the graph data brings.
type Routes struct {
	maps map[uint64]*mapRoutes
}

type mapRoutes struct {
	waypoints map[string]waypoint // by uuid
	payloads  map[int]payload     // by flat placeable index
	followers map[int]Follower
}

// A route set's records, as this file names them.
type (
	waypoint = props.RouteWaypoint
	payload  = props.RoutePayload
)

// Follower is a path follower (a moving platform): where it starts and how it goes along its route (the client runs it from its own
// clock; the server only creates the platform).
type Follower = props.RouteFollower

// Route is the route of a payload: the path, and the flat placeable index of each of its waypoints with the distance at which it
// stands (the sum of the segments before it), which is how a phase end or an event waypoint is found on it.
type Route struct {
	Path      *path.Route
	Orient    bool
	Waypoints []Stop
}

// Stop is a waypoint of a route.
type Stop struct {
	Placeable int
	Distance  float32
}

// RoutesOf indexes the route sets of the graph data. Without graph data (nil) the result is empty, not nil.
func RoutesOf(graphs *graph.Store) *Routes {
	r := &Routes{maps: map[uint64]*mapRoutes{}}
	if graphs == nil {
		return r
	}
	for _, mapGUID := range graphs.MapsWithRoutes() {
		r.maps[mapGUID] = indexRoutes(graphs.Routes(mapGUID))
	}
	return r
}

// indexRoutes makes a route set's lookups; a nil set has empty ones.
func indexRoutes(set *props.RouteSet) *mapRoutes {
	if set == nil {
		set = &props.RouteSet{}
	}
	return &mapRoutes{
		waypoints: keyed(set.Waypoints, func(w waypoint) string { return w.UUID }),
		payloads:  keyed(set.Payloads, func(p payload) int { return p.Placeable }),
		followers: keyed(set.Followers, func(f Follower) int { return f.Placeable }),
	}
}

// keyed maps each record by its key; of two with one key the later stays.
func keyed[K comparable, R any](records []R, key func(R) K) map[K]R {
	byKey := make(map[K]R, len(records))
	for _, record := range records {
		byKey[key(record)] = record
	}
	return byKey
}

// chain is the waypoints from a start, in the order the client builds the route.
func (m *mapRoutes) chain(start string) []waypoint {
	var out []waypoint
	seen := map[string]bool{}
	for at, ok := m.waypoints[start]; ok && !seen[at.UUID]; at, ok = m.waypoints[at.Next] {
		seen[at.UUID] = true
		out = append(out, at)
	}
	return out
}

// Payload is the route of the payload with that flat placeable index; false when the map has none.
func (r *Routes) Payload(mapGUID uint64, placeable int) (*Route, bool) {
	if r == nil {
		return nil, false
	}
	m := r.maps[mapGUID]
	if m == nil {
		return nil, false
	}
	p, ok := m.payloads[placeable]
	if !ok {
		return nil, false
	}
	chain := m.chain(p.Start)
	if len(chain) < 2 {
		return nil, false
	}
	var points []path.Waypoint
	for _, w := range chain {
		points = append(points, path.Waypoint{A: w.A, B: w.B, C: w.C, D: w.D, Up: w.Up})
	}
	route := &Route{Path: path.New(points), Orient: p.Orient}
	var distance float32
	for k, w := range chain {
		route.Waypoints = append(route.Waypoints, Stop{Placeable: w.Placeable, Distance: distance})
		if k < route.Path.Segments() {
			distance += route.Path.SegmentLength(k)
		}
	}
	return route, true
}

// Payloads are the flat placeable indexes of a map's payloads, ascending, with those that have no route to walk (Payload).
func (r *Routes) Payloads(mapGUID uint64) []int {
	if r == nil || r.maps[mapGUID] == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(r.maps[mapGUID].payloads))
}

// Followers lists the moving platforms of a map in ascending order, each as the index that Follower and FollowerRoute take.
func (r *Routes) Followers(mapGUID uint64) []int {
	if r == nil || r.maps[mapGUID] == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(r.maps[mapGUID].followers))
}

// Follower is the path follower with that flat placeable index.
func (r *Routes) Follower(mapGUID uint64, placeable int) (Follower, bool) {
	if r == nil || r.maps[mapGUID] == nil {
		return Follower{}, false
	}
	f, ok := r.maps[mapGUID].followers[placeable]
	return f, ok
}

// FollowerRoute is the route a path follower goes along, from its start waypoint; false when it has no chain.
func (r *Routes) FollowerRoute(mapGUID uint64, placeable int) (*path.Route, Follower, bool) {
	f, ok := r.Follower(mapGUID, placeable)
	if !ok {
		return nil, f, false
	}
	chain := r.maps[mapGUID].chain(f.Start)
	if len(chain) < 2 {
		return nil, f, false
	}
	var points []path.Waypoint
	for _, w := range chain {
		points = append(points, path.Waypoint{A: w.A, B: w.B, C: w.C, D: w.D, Up: w.Up})
	}
	return path.New(points), f, true
}

// phaseVar is the entity variable a phase end carries its phase number in, which the game mode reads; the graph that writes it
// has the number in its own variable of the same id.
const phaseVar = 0x2934

// PayloadConfig adds to cfg what the runner of an object with a route needs: the route, where on it the phases end (by phase
// number) and the event waypoints. False when the map gives the object no route.
func (t *Table) PayloadConfig(mapGUID, mode uint64, o Object, cfg Config) (Config, bool) {
	route, ok := t.Routes().Payload(mapGUID, o.Placeable)
	if !ok {
		return cfg, false
	}
	cfg.Route = route
	ends := map[int]float32{}
	for _, other := range t.Objects(mapGUID, mode) {
		if len(other.Graphs) == 0 {
			continue
		}
		for _, stop := range route.Waypoints {
			if stop.Placeable != other.Placeable {
				continue
			}
			for _, phase := range t.PhasesEnded(other) {
				ends[phase] = stop.Distance
			}
			cfg.Events = append(cfg.Events, runtime.RouteEvent{Distance: stop.Distance, Entity: other.Entity()})
		}
	}
	cfg.PhaseEnds = ends
	slices.SortFunc(cfg.Events, func(a, b runtime.RouteEvent) int { return cmp.Compare(a.Distance, b.Distance) })
	return cfg, true
}

// PhasesEnded are the phases an object ends when the payload passes it: the number of each of its graphs that writes phaseVar to
// the entity (0 for a graph that is given none).
func (t *Table) PhasesEnded(o Object) []int {
	if t == nil || t.graphs == nil {
		return nil
	}
	var phases []int
	for _, g := range o.Graphs {
		if writesPhase(t.graphs.Graph(g.Index)) {
			phases = append(phases, g.Int(phaseVar, 0))
		}
	}
	return phases
}

func writesPhase(g *graph.Graph) bool {
	return g != nil && slices.ContainsFunc(g.Nodes, func(n *graph.Node) bool {
		if n.Class != "STUStatescriptActionSetVar" {
			return false
		}
		out, ok := expr.Lvalue(n.Field("m_out_Var"))
		return ok && out == expr.VarRef{Scope: expr.EntityScope, ID: phaseVar}
	})
}
