// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package mapobjs is the objects of a map that the server creates and runs: the health pack pads, the spawn walls and doors,
// the scripted bodies, the spawn rooms and volumes of the PvP maps. Each is a placeable of the map the client does not make
// itself (it has no client id): the server sends its create, and runs the statescript graphs of its definition on it.
//
// The table (table.go) holds, for each map, the objects that run graphs and the variables they start with, as the install has them:
// the placeables of the entity chunk, the graphs of their definitions and the map's variables over the definitions'
// (graph.Store.Placed). This package says only what a map has in a mode; running one kind of object as a feature is its own package's
// work (the health packs: package packs).
package mapobjs

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Graph is a graph an object runs and the variables it runs with, by the number the graph uses: a bool, an int, a float64, an
// identifier (uint64) or a placeable's entity (expr.Entity, varsOf).
type Graph struct {
	Index int
	Vars  map[int]any
}

// Object is a server-created placeable of a map.
type Object struct {
	Placeable  int    // the index the client names it by: its place in the map's ENTITY chunk plus the map's first entity
	Definition uint64 // its 003 entity
	// Identifier is the mode identifier a game mode must list for the object to stand; 0: every mode.
	Identifier uint64
	Position   [3]float64
	Rotation   [4]float64 // x y z w
	Scale      [3]float64
	// Tags are the target tags the placeable carries; the modes find objects by them.
	Tags []uint64
	// Kind is the kind bits of the object's filter word (component 26), set by the package that hosts the object (packs.Kind for a
	// pad); 0: not known. The create carries them, so the clients have the same bits, which the entity filters test.
	Kind uint64
	// Area is the oriented boxes of the object's area (a control point's zone); none for an object without one.
	Area   []Box
	Graphs []Graph
	// EntityVars are the entity variables its definition's schema and then the map's set (graph.Store.SchemaOf): Start writes them
	// once the graphs are made, before they run.
	EntityVars []runtime.VarValue
}

// Box is an oriented box of an object's area, as the install's area chunk has it.
type Box = graph.Box

// Inside reports whether a point is in the object's area (any of its boxes).
func (o Object) Inside(p [3]float64) bool {
	for _, b := range o.Area {
		if b.Contains(p) {
			return true
		}
	}
	return false
}

// Entity is the object's entity id: the server's name for a placeable, 0x80000000 with its index.
func (o Object) Entity() uint32 { return 0x80000000 | uint32(o.Placeable) }

// Runs returns the object's graph with that index.
func (o Object) Runs(index int) (Graph, bool) {
	for _, g := range o.Graphs {
		if g.Index == index {
			return g, true
		}
	}
	return Graph{}, false
}

// Bool is a variable of the graph as a bool (false when it is not set or is not one).
func (g Graph) Bool(id int) bool { v, _ := g.Vars[id].(bool); return v }

// Int is a variable of the graph as an int; def when it is not set or is not a number.
func (g Graph) Int(id, def int) int {
	switch v := g.Vars[id].(type) {
	case int:
		return v
	case float64:
		return int(v)
	}
	return def
}

// Table is the objects of every map, and which identifiers each mode keeps. The objects come from the install (graph.Store.Placed and
// Statics); a map's are built the first time they are asked for.
type Table struct {
	graphs  *graph.Store      // the install's graph data; a definition's Flags come from it too
	names   *expr.Names       // the version tables' names the variables are read with
	flags   map[uint64]string // PutFlags' answers, over the store's
	routes  *Routes
	modes   *props.Data
	volumes map[uint64][]Volume

	mu     sync.Mutex
	built  map[uint64]*mapSet
	extras map[uint64][]Object // PutStatic's
}

// mapSet is one map's objects in the order of its entity chunk, built once. objects run a graph; idle run none, or none the data
// has: the statics are picked from these.
type mapSet struct {
	objects, idle []Object
}

// LoadTable is the table over the install's graph data: the entities that run graphs, the statics, the routes, the kill
// volumes and what each definition is made of; names are the version tables' names its variables are read with. The data folder gives the modes' layers (collision_props_174.json); nil graphs give no objects.
func LoadTable(dataDir string, graphs *graph.Store, names *expr.Names) (*Table, error) {
	modes, err := props.LoadData(filepath.Join(dataDir, "collision_props_174.json"))
	if err != nil {
		return nil, err
	}
	t := &Table{modes: modes, graphs: graphs, names: names, flags: map[uint64]string{}, built: map[uint64]*mapSet{}, extras: map[uint64][]Object{}}
	t.routes, t.volumes = RoutesOf(graphs), volumesOf(graphs)
	return t, nil
}

// set is a map's objects, built at the first ask; an empty set for a map the graph data does not know.
func (t *Table) set(mapGUID uint64) *mapSet {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s, done := t.built[mapGUID]; done {
		return s
	}
	s := &mapSet{}
	t.built[mapGUID] = s
	if t.graphs == nil {
		return s
	}
	first, known := t.graphs.FirstEntity(mapGUID)
	if !known {
		return s
	}
	tags := map[int][]uint64{}
	for _, p := range t.graphs.Points(mapGUID) {
		tags[p.Index] = p.Tags
	}
	type indexed struct {
		index int
		o     Object
	}
	var idle []indexed
	for _, p := range t.graphs.Placed(mapGUID) {
		o := Object{
			Placeable: p.Index + first, Definition: p.Definition, Identifier: p.Identifier,
			Position: p.Position, Rotation: p.Rotation, Scale: p.Scale, Tags: tags[p.Index], Area: p.Area,
		}
		for _, g := range t.graphs.GraphsOf(p) {
			if t.graphs.Graph(g.Graph) == nil { // a graph the data lacks is run by nobody
				runtime.CensusLackedGraph("mapobj", g.Graph)
				continue
			}
			o.Graphs = append(o.Graphs, Graph{Index: g.Graph, Vars: varsOf(g, first, t.names)})
		}
		o.EntityVars = entities.PlacedSchema(t.graphs.EntitySchemaOf(p), first, t.names)
		if len(o.Graphs) > 0 {
			legacy := runtime.SchemaValues(t.graphs.SchemaOf(p), nil, t.names, func(index int) expr.Value {
				return expr.Entity{ID: 0x80000000 | uint32(index+first)} // named as Object.Entity names a placeable
			})
			o.EntityVars = append(legacy, o.EntityVars...)
			s.objects = append(s.objects, o)
		} else {
			idle = append(idle, indexed{p.Index, o})
			if t.Has(o.Definition, 'S') {
				// An authored component with no initial graph is still a
				// launch target (for example a mission's hack terminal).
				s.objects = append(s.objects, o)
			}
		}
	}
	// a static object carries its target tags too (the points' list holds every tagged placeable the server makes: a flag's
	// stand, which its graph finds by the tag), after commit 2d2869c3
	//
	// A static whose definition has a statescript component with no initial graph (m_initialGraphs empty) still has that component in the
	// client, and a graph is launched on it later (STUStatescriptActionPlayScript at the entity: Uprising's hacks 0xD48 n26/n27/n61 launch
	// the capture 0xD56 on the terminals 0x17B3, which they find by their tags). It also runs, with no graph of its own, so a launch
	// has a component to run in; it stays among the idle placeables, where its tags and place are read as a marker's.
	for _, p := range t.graphs.Statics(mapGUID) {
		o := Object{
			Placeable: p.Index + first, Definition: p.Definition, Identifier: p.Identifier,
			Position: p.Position, Rotation: p.Rotation, Scale: p.Scale, Tags: tags[p.Index],
			EntityVars: entities.PlacedSchema(p.EntitySchema, first, t.names),
		}
		if t.scriptHost(o.Definition) {
			s.objects = append(s.objects, o)
		}
		idle = append(idle, indexed{p.Index, o})
	}
	slices.SortStableFunc(s.objects, func(a, b Object) int { return a.Placeable - b.Placeable })
	slices.SortStableFunc(idle, func(a, b indexed) int { return a.index - b.index })
	for _, i := range idle {
		s.idle = append(s.idle, i.o)
	}
	return s
}

// identifierClasses are the config var classes that name an identifier by reference. The evaluator gives nil for one that names
// nothing; the runner is then given the identifier 0 (varsOf).
var identifierClasses = map[string]bool{"STUConfigVarTargetTag": true, "STUConfigVarEntityDefinition": true}

// varsOf are the values of a graph's variables as the server's runner reads them: a bool, an int, a float, a text, an
// identifier (uint64), a colour, an array, or an entity reference. Entity references name placeables by their resolved
// index in the map chunk (m_placeable). Later entries replace earlier ones. The setup guard 0xC5A reads its team areas
// through these references.
func varsOf(g graph.BodyGraph, first int, names *expr.Names) map[int]any {
	classes := map[int]string{} // the class of each variable's value
	for _, entry := range g.Overrides {
		o := data.Obj(entry)
		id := int(data.GUID(o["m_decl"]) & 0xFFFF)
		value := data.Obj(o["m_value"])
		classes[id], _ = value["$"].(string)
	}
	place := func(index int) expr.Value { return expr.Entity{ID: 0x80000000 | uint32(index+first)} }
	out := map[int]any{}
	for _, v := range runtime.GraphOverrides(g.Overrides, nil, names, place) {
		switch x := v.Value.(type) {
		case bool, int, float64, string, expr.Color, expr.Entity, expr.Array:
			out[v.ID] = x
		case expr.Asset:
			out[v.ID] = x.GUID
		case nil:
			if identifierClasses[classes[v.ID]] {
				out[v.ID] = uint64(0)
			}
		}
	}
	return out
}

// PutStatic adds an object to a map's statics; tests stand one on a map with it.
func (t *Table) PutStatic(mapGUID uint64, o Object) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.extras[mapGUID] = append(t.extras[mapGUID], o)
}

// Flags are the letters of what a definition is made of (graph.Store.Flags): M a model, V the heroes' movement component, R a physics prop, S a
// statescript, E an escort, I a mirrored idle animation, L a local one, T target tags, C the carry marker, P STUUnsynchronizedMoverComponent (Carries), K and X its
// configuration as a breakable prop.
func (t *Table) Flags(definition uint64) string {
	if t == nil {
		return ""
	}
	if flags, put := t.flags[definition]; put {
		return flags
	}
	if t.graphs == nil {
		return ""
	}
	return t.graphs.Flags(definition)
}

// Carries says whether the client makes an object of the definition the parent of a body that stands on it: the ground probe's
// owner rule names the hit's entity only when
// it has component 0x4D (the carry marker, C) and one of 0x27 (the movement component, V, which the lifts' STUParametricMovementComponent also gives:
// the client builds 0x1C for them), 0x1B (a mirrored idle animation, I) or 0x62 (STUUnsynchronizedMoverComponent, P). Whether the object moves does
// not enter: a static marked object with STUUnsynchronizedMoverComponent (Junkertown-style props 0x1520, 0x197D, 0x24A8, the kill volumes 0x15E6/7,
// 0x1E9B, 0x3DCF/0) is a parent on the client, its state then names it with the place in its frame.
func (t *Table) Carries(definition uint64) bool {
	f := t.Flags(definition)
	return strings.IndexByte(f, 'C') >= 0 && strings.ContainsAny(f, "VIP")
}

// PutFlags gives a definition these letters in place of the store's. It takes no lock: it is for a table no match reads yet.
func (t *Table) PutFlags(definition uint64, flags string) { t.flags[definition] = flags }

// Routes are the routes of the maps.
func (t *Table) Routes() *Routes {
	if t == nil {
		return nil
	}
	return t.routes
}

// Has reports whether the definition has the component the letter names.
func (t *Table) Has(definition uint64, flag byte) bool {
	return strings.IndexByte(t.Flags(definition), flag) >= 0
}

// Objects are the objects that stand on a map in a game mode, in the table's order: the ones that need no mode identifier, and
// the ones whose identifier the mode lists (as the map's other placeables, props.Data.ModeIdentifiers).
func (t *Table) Objects(mapGUID, mode uint64) []Object {
	if t == nil {
		return nil
	}
	return t.standing(t.set(mapGUID).objects, mode)
}

// Statics are the objects of the server that stand on a map in a game mode with a model and no graph that can run, and that
// the entry does not create (flag W: the client's loading waits for those, and the match creates them with the entry): the client
// has them only when the server creates them. The same layer rule as Objects.
func (t *Table) Statics(mapGUID, mode uint64) []Object {
	if t == nil {
		return nil
	}
	var out []Object
	for _, o := range t.standing(t.set(mapGUID).idle, mode) {
		if t.Has(o.Definition, 'M') && !t.Has(o.Definition, 'W') && !t.scriptHost(o.Definition) { // a script host runs (set)
			out = append(out, o)
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return append(out, t.standing(t.extras[mapGUID], mode)...)
}

func (t *Table) standing(all []Object, mode uint64) []Object {
	var kept []uint64
	if t.modes != nil {
		kept = t.modes.ModeIdentifiers(mode, true)
	}
	var out []Object
	for _, o := range all {
		if o.Identifier == 0 || slices.Contains(kept, o.Identifier) {
			out = append(out, o)
		}
	}
	return out
}

// scriptHost reports whether a placeable of the definition that runs no graph of its own still has a statescript component (set).
func (t *Table) scriptHost(definition uint64) bool {
	if t.Has(definition, 'S') {
		return true
	}
	d, ok := t.graphs.Definition(definition)
	return ok && d.Has("STUStatescriptComponent")
}

// Every is every object of a map that runs a graph, in the table's order and whatever the mode; each names the identifier a mode must
// list for it to stand (Lists). It is for a reader that shows the whole map: a match takes Objects.
func (t *Table) Every(mapGUID uint64) []Object {
	if t == nil {
		return nil
	}
	return t.set(mapGUID).objects
}

// Markers are the placeables of a map in a game mode that run no graph (or none the data has) and carry target tags: the places a
// mode's graphs find by tag (the tutorial's dashes go to the marker a launch's parameter tags). Read from the install with the
// rest of the map (the points' tags), where main extracts them to data/map_markers_174.json; the same layer rule as Objects.
func (t *Table) Markers(mapGUID, mode uint64) []Object {
	if t == nil {
		return nil
	}
	var out []Object
	for _, o := range t.standing(t.set(mapGUID).idle, mode) {
		if len(o.Tags) > 0 {
			out = append(out, o)
		}
	}
	return out
}

// EveryIdle is Every for the placeables that run no graph, in the order of the map's entity chunk: the ones Statics picks from.
func (t *Table) EveryIdle(mapGUID uint64) []Object {
	if t == nil {
		return nil
	}
	return t.set(mapGUID).idle
}

// Lists reports whether a game mode keeps the placeables with the identifier. An object with identifier 0 stands in every mode, which
// this does not say: it answers for the mode's list alone.
func (t *Table) Lists(mode, identifier uint64) bool {
	return t != nil && t.modes != nil && slices.Contains(t.modes.ModeIdentifiers(mode, true), identifier)
}

// Running returns the objects of a map and mode that run a graph.
func Running(objects []Object, graph int) []Object {
	var out []Object
	for _, o := range objects {
		if _, ok := o.Runs(graph); ok {
			out = append(out, o)
		}
	}
	return out
}
