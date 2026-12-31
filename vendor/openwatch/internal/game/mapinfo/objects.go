// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapinfo

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/packs"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/guid"
)

// ObjectsReply is the answer to map.objects.
type ObjectsReply struct {
	Map         string   `json:"map"`
	FirstEntity *int     `json:"first_entity,omitempty"`
	Objects     []Object `json:"objects"`
}

// Object is a placeable of the map that the server makes, or a bot that a spawner makes (Placeable -1).
type Object struct {
	Placeable  int        `json:"placeable"` // its place in the map's entity chunk
	Entity     string     `json:"entity,omitempty"`
	Kind       string     `json:"kind"`
	Label      string     `json:"label"`
	Hero       string     `json:"hero,omitempty"`
	Identifier string     `json:"identifier,omitempty"`
	Modes      *[]string  `json:"modes,omitempty"` // the modes that list the identifier; nil for an object of every mode
	Position   [3]float64 `json:"position"`
	Rotation   [4]float64 `json:"rotation"`
	Graphs     []int      `json:"graphs"`
	Teams      []int      `json:"teams"`
	Tags       []string   `json:"tags"`
}

// Objects describes a map's objects, in a game mode or (nil) in all of them, ascending by placeable, then its bots.
func (s Source) Objects(mapGUID uint64, mode *uint64) (ObjectsReply, error) {
	first, known := s.Graphs.FirstEntity(mapGUID)
	planted := s.Bots.Planted(mapGUID)
	if !known && len(planted) == 0 {
		return ObjectsReply{}, ErrNoMap
	}
	reply := ObjectsReply{Map: guid.Format(mapGUID), Objects: []Object{}}
	if known {
		reply.FirstEntity = &first
	}
	d := describer{Source: s, mapGUID: mapGUID, first: first, points: map[int]graph.Point{}, checkpoints: s.checkpointsOf(mapGUID, first)}
	all := slices.Clone(s.Table.Every(mapGUID))
	for _, p := range s.Graphs.Points(mapGUID) {
		d.points[p.Index] = p
		all = append(all, mapobjs.Object{Placeable: p.Index + first, Identifier: p.Identifier, Position: p.Position, Rotation: p.Rotation, Tags: p.Tags, Area: p.Area})
	}
	all = append(all, s.Table.EveryIdle(mapGUID)...)
	answered := map[int]bool{} // one placeable can be in all three lists
	for _, o := range all {
		if !answered[o.Placeable] && s.stands(mode, o.Identifier) {
			answered[o.Placeable] = true
			reply.Objects = append(reply.Objects, d.describe(o))
		}
	}
	slices.SortFunc(reply.Objects, func(a, b Object) int { return cmp.Compare(a.Placeable, b.Placeable) })
	for _, b := range planted {
		if s.stands(mode, b.Identifier) {
			reply.Objects = append(reply.Objects, describeBot(b))
		}
	}
	return reply, nil
}

// describeBot is the entry of a bot, which has no placeable and no graphs of its own.
func describeBot(b bots.Planted) Object {
	return Object{
		Placeable: -1,
		Kind:      "bot",
		Label:     b.Name,
		Hero:      guid.Format(b.Hero),
		Position:  place(b.Position),
		Rotation:  quat(b.Rotation),
		Graphs:    []int{},
		Teams:     []int{b.Team},
		Tags:      []string{},
	}
}

// checkpointsOf are the stops of all the map's payload routes by the placeable that makes them.
func (s Source) checkpointsOf(mapGUID uint64, first int) map[int]Stop {
	out := map[int]Stop{}
	routes := s.Table.Routes()
	for _, p := range routes.Payloads(mapGUID) {
		if r, ok := routes.Payload(mapGUID, p); ok {
			for _, stop := range s.stopsOf(mapGUID, first, r) {
				out[stop.Placeable] = stop
			}
		}
	}
	return out
}

// describer is what the objects of one map are described with.
type describer struct {
	Source
	mapGUID     uint64
	first       int
	points      map[int]graph.Point // by place in the chunk
	checkpoints map[int]Stop        // likewise
}

func (d describer) describe(o mapobjs.Object) Object {
	index := o.Placeable - d.first
	point := d.points[index]
	out := Object{Placeable: index, Entity: fmt.Sprintf("0x%08X", o.Entity()), Identifier: short(o.Identifier),
		Position: place(o.Position), Rotation: quat(o.Rotation), Graphs: []int{}, Teams: append([]int{}, point.Teams...), Tags: []string{}}
	out.Kind, out.Label = d.kindOf(o, point.Teams)
	if o.Identifier != 0 {
		modes := []string{}
		if d.Modes != nil {
			for _, mode := range d.Modes(d.mapGUID) {
				if d.Table.Lists(mode, o.Identifier) {
					modes = append(modes, guid.Format(mode))
				}
			}
		}
		out.Modes = &modes
	}
	for _, g := range o.Graphs {
		out.Graphs = append(out.Graphs, g.Index)
	}
	for _, tag := range point.Tags {
		out.Tags = append(out.Tags, short(tag))
	}
	return out
}

// kindOf says what an object is. The first case that holds decides; docs/ADMIN-PROTOCOL.md documents the words.
func (d describer) kindOf(o mapobjs.Object, teams []int) (kind, label string) {
	routes := d.Table.Routes()
	if _, ok := routes.Payload(d.mapGUID, o.Placeable); ok {
		return "payload", "payload"
	}
	if _, _, ok := routes.FollowerRoute(d.mapGUID, o.Placeable); ok {
		return "platform", "moving platform"
	}
	if _, ok := o.Runs(packs.LargeRoot); ok {
		return "pad", "large health pad"
	}
	if _, ok := o.Runs(packs.SmallRoot); ok {
		return "pad", "small health pad"
	}
	stop, ends := d.checkpoints[o.Placeable-d.first]
	switch {
	case d.isControlPoint(o):
		return "point", "control point"
	case len(o.Graphs) > 0 && ends:
		return "graph", fmt.Sprintf("checkpoint %s (phase %d ends at %.0f m)", stop.Letter, stop.Phase, math.Round(stop.Distance))
	case len(o.Graphs) > 0:
		return "graph", fmt.Sprintf("scripted object (graph 0x%X)", o.Graphs[0].Index)
	case len(teams) > 0:
		return "spawn", "spawn point"
	case len(o.Tags) > 0:
		return "spawn", "tagged point"
	}
	return "other", "static object"
}

// isControlPoint reports whether the object has a zone and a graph that shows something on the players' screens. HYPOTHESIS (from
// the data of King's Row, Dorado, Nepal and others): only a control point has both. Refuted by a capture point without such a
// node, or by another kind of object with a zone and one.
func (d describer) isControlPoint(o mapobjs.Object) bool {
	if len(o.Area) == 0 {
		return false
	}
	for _, g := range o.Graphs {
		if script := d.Graphs.Graph(g.Index); script != nil && slices.ContainsFunc(script.Nodes, func(n *graph.Node) bool { return n.Class == "STUStatescriptStateUXPresenter" }) {
			return true
		}
	}
	return false
}
