// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"slices"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Object is a placeable with graphs of its own, which the mode's runner runs along with the mode's graph (a spawn room's wall).
type Object struct {
	Entity     uint32
	Definition uint64
	Graphs     []ObjectGraph
	// EntityVars are the entity variables the definition's schema and then the map's set (graph.Store.SchemaOf), written once its
	// graphs are made, before they run.
	EntityVars []runtime.VarValue
}

// ObjectGraph is a graph by its index, and the values its instance is created with.
type ObjectGraph struct {
	Graph int
	Vars  []runtime.VarValue
}

// MapObjects are the entities of a map that stand in a game mode and run graphs, in the order of the map's entity chunk. A graph the
// data does not hold is listed too: whether it can run is the runner's to say. first is the map's first entity.
func MapObjects(store *graph.Store, names *expr.Names, mode graph.Mode, mapGUID uint64, first int) []Object {
	var objects []Object
	for _, p := range store.Placed(mapGUID) {
		if !stands(mode, p.Identifier) {
			continue
		}
		if graphs := store.GraphsOf(p); len(graphs) > 0 {
			objects = append(objects, mapObject(store, names, p, graphs, first))
		}
	}
	return objects
}

// mapObject is a placeable with its graphs (graph.Store.GraphsOf). Its values are read without a warner.
func mapObject(store *graph.Store, names *expr.Names, p graph.Placed, graphs []graph.BodyGraph, first int) Object {
	o := Object{
		Entity:     0x80000000 | uint32(p.Index+first),
		Definition: p.Definition,
		Graphs:     make([]ObjectGraph, len(graphs)),
		EntityVars: append(runtime.SchemaValues(store.SchemaOf(p), nil, names, placeOf(first)),
			entities.PlacedSchema(store.EntitySchemaOf(p), first, names)...),
	}
	for i, g := range graphs {
		o.Graphs[i] = ObjectGraph{Graph: g.Graph, Vars: overrides(g, first, nil, names)}
	}
	return o
}

// stands reports whether a placeable with that mode identifier is on the map in the mode.
func stands(mode graph.Mode, identifier uint64) bool {
	return identifier == 0 || slices.Contains(mode.Identifiers, identifier)
}

// DefinitionGraphs are the graphs of an entity definition with the variables the definition sets on them, as a map object's
// are read (MapObjects): the mode entity's own graphs when its definition is the map's (Config.EntityGraphs). first is the map's
// first entity (an entity reference names a placeable of the map's chunk). Nil for a definition the data does not have.
func DefinitionGraphs(store *graph.Store, names *expr.Names, def uint64, first int) []ObjectGraph {
	d, ok := store.Definition(def)
	if !ok {
		return nil
	}
	var out []ObjectGraph
	var warn *expr.Warner
	for _, g := range d.Graphs {
		if g.Graph == graph.NoGraph {
			continue
		}
		out = append(out, ObjectGraph{Graph: g.Graph, Vars: overrides(g, first, warn, names)})
	}
	return out
}

// placeOf names a placeable of the map by its place in the entity chunk, as MapObjects names it.
func placeOf(first int) func(int) expr.Value {
	return func(index int) expr.Value { return expr.Entity{ID: 0x80000000 | uint32(index+first)} }
}

// overrides are the values a graph's entries give its variables when the instance is created, in the order the variables are
// created in. An entity reference stands over a plain value of the same variable, wherever its entry is; its value is the entity
// of the placeable that its UUID names (CODE: the client's evaluator 0xccdff0), and one that names none sets nothing.
func overrides(item graph.BodyGraph, first int, warn *expr.Warner, names *expr.Names) []runtime.VarValue {
	var plain []any
	var references []runtime.VarValue
	for _, entry := range item.Overrides {
		o := data.Obj(entry)
		value := data.Obj(o["m_value"])
		if data.Str(value["$"]) != "STUConfigVarEntityReference" {
			plain = append(plain, entry)
			continue
		}
		reference := runtime.VarValue{Scope: expr.InstanceScope, ID: int(data.GUID(o[stuname.M_decl]) & 0xFFFF)}
		if index, found := value["m_placeable"]; found {
			reference.Value = placeOf(first)(data.Int(index))
		}
		references = withValue(references, reference)
	}
	values := runtime.GraphOverrides(plain, warn, names, placeOf(first))
	for _, reference := range references {
		if reference.Value != nil {
			values = withValue(values, reference)
		}
	}
	return values
}

// withValue is the list with v in the place of its variable's value, or at the end when the variable is new.
func withValue(values []runtime.VarValue, v runtime.VarValue) []runtime.VarValue {
	for i := range values {
		if values[i].ID == v.ID {
			values[i].Value = v.Value
			return values
		}
	}
	return append(values, v)
}

// Point is a tagged entity of the map: a place the graphs search for by its tags.
type Point struct {
	Entity     uint32
	Definition uint64
	Position   expr.Vec3
	Rotation   [4]float64 // x y z w
	Tags       []uint64
	Teams      []int // 0 and 1 the teams, 4 everyone
	// Area is the boxes of its volume; none for a plain point.
	Area []graph.Box
}

// MapPoints are the tagged entities of a map that stand in a game mode: first those the server makes an entity for, in chunk order,
// then those the clients alone make (a mission's spawn references, the vehicle spawners), which the graphs find by tag all the same.
func MapPoints(store *graph.Store, mode graph.Mode, mapGUID uint64, first int) []Point {
	var out []Point
	for _, p := range slices.Concat(store.Points(mapGUID), store.ClientPoints(mapGUID)) {
		if !stands(mode, p.Identifier) {
			continue
		}
		out = append(out, Point{
			Entity: 0x80000000 | uint32(p.Index+first), Definition: p.Definition,
			Position: expr.Vec3{X: p.Position[0], Y: p.Position[1], Z: p.Position[2]}, Rotation: p.Rotation,
			Tags: p.Tags, Teams: p.Teams, Area: p.Area,
		})
	}
	return out
}
