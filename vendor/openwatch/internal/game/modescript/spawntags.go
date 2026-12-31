// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"slices"
	"sort"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// The spawn points of a mode's first phase, read from the mode's graph and the map's points: where the bodies the match makes
// itself stand before the mode's spawn manager answers for them (the match's own spawns, catalog.GameMaps.Find).
//
// The spawn manager (expr.SpawnNames.Manager, 0xC8F) finds a team's candidates with FindEntities (n1 for team 0, n2 for team 1):
// any of the tag at the team's index of the mode entity's spawn tags (mode.spawn_tags; m_acceptTargetTags is spawn_tags[team]) and all of
// its instance variable spawn_manager.all_tags (m_requireTargetTags), which the state that plays it may give it (STUStatescriptStateSubScript's init entries:
// tag.spawn in 0xF4A n515 and 0xD76 n58/n117, none in the other mode graphs). No team test is in the search: a point's spawn teams
// (STUECSpawnInstanceData, Point.Teams) are not what picks it, the tag is (the per-entity test: any of, all of, none of tags;
// MEASURED d38: 68 points of tag 0x341, which the mode gives team 1, list team 0, the Tutorial's and 48 of the ball maps among them).

// spawnFlow is what the walk of a mode graph from its entries finds first: the value each team's spawn tag is written with, the
// constant each variable is written with, and the state that plays the spawn manager.
type spawnFlow struct {
	names   expr.SpawnNames
	tags    map[int]any // by team index: the config var of the first write of the team's spawn tag
	whole   any         // the config var of the first write of the whole list (a SetVar with no index), when it came first
	consts  map[expr.VarRef]any
	manager *graph.Node
}

// walkSpawnFlow walks the graph's nodes from its plain entries, breadth first, each node's plugs in the order of their field
// paths and each plug's links in their order: the first write the walk meets of an index of the spawn tags is the first phase's.
// HYPOTHESIS that this order is the order the graph writes them: it is for every mode graph whose writes sit behind a switch (the
// switch's first case first: 0xD76 n18 on 8369 case 0 -> n17 0x310, n16 0x341; 0xEC2's first Control round n92 0x310, n93 0x341,
// whose round the graph draws at random, pos 105, 107 and 269); refuted by a recording where the first bodies the spawn manager
// answers for stand at points of another tag.
func walkSpawnFlow(g *graph.Graph, names expr.SpawnNames) spawnFlow {
	f := spawnFlow{names: names, tags: map[int]any{}, consts: map[expr.VarRef]any{}}
	var queue []*graph.Node
	seen := map[int]bool{}
	for _, n := range g.Nodes {
		if n != nil && n.Class == entryClass {
			queue, seen[n.Pos] = append(queue, n), true
		}
	}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		f.visit(n)
		plugs := n.Plugs()
		paths := make([]string, 0, len(plugs))
		for path := range plugs {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		for _, path := range paths {
			for _, l := range graph.LinksOf(plugs[path]) {
				if next := g.Node(l.Pos); next != nil && !seen[next.Pos] {
					queue, seen[next.Pos] = append(queue, next), true
				}
			}
		}
	}
	return f
}

const (
	entryClass  = "STUStatescriptEntry"
	setVarClass = "STUStatescriptActionSetVar"
	// arrayAddClass is the action that adds a value to a list variable (nodes' arrayAdd).
	arrayAddClass = stuname.STUStatescriptActionArrayAdd
)

func (f *spawnFlow) visit(n *graph.Node) {
	if f.manager == nil && playsGraph(n.Fields, f.names.Manager) {
		f.manager = n
	}
	if n.Class != setVarClass {
		return
	}
	out, ok := expr.Dynamic(n.Field("m_out_Var"))
	if !ok {
		return
	}
	value := n.Field("m_value")
	if out.Scope == expr.EntityScope && out.ID == f.names.TagsVar {
		index, hasIndex := n.Field("m_index").(data.Object)
		if !hasIndex {
			if f.whole == nil && len(f.tags) == 0 {
				f.whole = value
			}
			return
		}
		i := data.Int(index["m_value"])
		if _, set := f.tags[i]; !set && f.whole == nil {
			f.tags[i] = value
		}
		return
	}
	if _, set := f.consts[out]; !set && expr.IsConstant(value) {
		f.consts[out] = value
	}
}

// playsGraph says whether a node's fields name the graph (a state that plays it).
func playsGraph(fields data.Object, index int) bool {
	found := false
	var walk func(v any)
	walk = func(v any) {
		if found {
			return
		}
		switch x := v.(type) {
		case data.Object:
			for _, item := range x {
				walk(item)
			}
		case data.List:
			for _, item := range x {
				walk(item)
			}
		default:
			if data.IsGUIDText(v) {
				if g := data.GUID(v); g>>48 == graph.GraphType && int(g&0xFFFFFFFFFFFF) == index {
					found = true
				}
			}
		}
	}
	walk(fields)
	return found
}

// initValue is the init entry (m_decl naming the variable) a state that plays a graph gives the variable; nil when none.
func initValue(fields data.Object, id int) any {
	var found any
	var walk func(v any)
	walk = func(v any) {
		if found != nil {
			return
		}
		switch x := v.(type) {
		case data.Object:
			if key, ok := x[stuname.M_decl]; ok && data.IsGUIDText(key) && int(data.GUID(key)&0xFFFF) == id && x["m_value"] != nil {
				found = x["m_value"]
				return
			}
			for _, item := range x {
				walk(item)
			}
		case data.List:
			for _, item := range x {
				walk(item)
			}
		}
	}
	walk(fields)
	return found
}

// firstPhase answers the expressions of the first writes as the mode entity stands when the first phase begins: a variable the
// graph writes a constant to holds that constant (0xF4A n103: the attacking team 1), the instance variable that holds the current
// phase's end (mode.phase_end, which 0xF4A n133 stacks) holds the map's first phase end, and that entity's variables are the ones the
// map sets on it.
type firstPhase struct {
	expr.BaseContext
	flow    *spawnFlow
	end     uint32
	endVars map[int]expr.Value
}

func (c firstPhase) Var(scope, id int) expr.Value {
	if scope == expr.InstanceScope && id == c.flow.names.PhaseEndVar && c.end != 0 {
		return expr.Entity{ID: c.end}
	}
	if cfg, ok := c.flow.consts[expr.VarRef{Scope: scope, ID: id}]; ok {
		return expr.Evaluate(cfg, c)
	}
	return nil
}

// KnowsEntities says the context is a world with entities (the map's phase end), so a list of config vars evaluates (13C0 n28).
func (firstPhase) KnowsEntities() bool { return true }

func (c firstPhase) Member(entity uint32, id int) expr.Value {
	if entity != c.end {
		return nil
	}
	return c.endVars[id]
}

// firstPhaseEnd is the map's phase end that stands in the mode and carries the first phase: the placeable running the phase-end
// graph whose phase variable (mode.phase) is 0, or that sets none (MEASURED d38: each attack map has one phase end with no phase,
// its others 1 and 2), and the variables the map sets on it.
func firstPhaseEnd(objects []Object, names expr.SpawnNames) (uint32, map[int]expr.Value) {
	for _, o := range objects {
		for _, g := range o.Graphs {
			if g.Graph != names.PhaseEnd {
				continue
			}
			vars := map[int]expr.Value{}
			for _, v := range g.Vars {
				vars[v.ID] = v.Value
			}
			if expr.ToInt(vars[names.Phase], 0) == 0 {
				return o.Entity, vars
			}
		}
	}
	return 0, nil
}

// SpawnTags are the tag each team's spawn points carry in the mode's first phase on the map, by team, and the tags every point the
// spawn manager picks must carry besides (its all-of list); false when the mode's graph writes no spawn tag (then it is not the mode
// graph that names the teams' rooms: the snowball and ball modes', 0x20, 0x59, and the free-for-all ones). first is the map's first
// entity.
func SpawnTags(store *graph.Store, names *expr.Names, mode graph.Mode, mapGUID uint64, first int) (byTeam map[int]uint64, all []uint64, ok bool) {
	g := store.Graph(mode.Graph)
	if g == nil {
		return nil, nil, false
	}
	sn := names.Spawn()
	flow := walkSpawnFlow(g, sn)
	if len(flow.tags) == 0 && flow.whole == nil {
		return nil, nil, false
	}
	end, endVars := firstPhaseEnd(MapObjects(store, names, mode, mapGUID, first), sn)
	ctx := firstPhase{BaseContext: expr.BaseContext{W: &expr.Warner{}, N: names}, flow: &flow, end: end, endVars: endVars}
	byTeam = map[int]uint64{}
	if flow.whole != nil {
		list, _ := expr.EvaluateRef(flow.whole, ctx).(expr.Array) // the whole list (slot 5): slot 4 of a list class is its first item
		for i, v := range list {
			if a, isTag := v.(expr.Asset); isTag && a.GUID != 0 {
				byTeam[i] = a.GUID
			}
		}
	}
	for i, cfg := range flow.tags {
		if a, isTag := expr.Evaluate(cfg, ctx).(expr.Asset); isTag && a.GUID != 0 {
			byTeam[i] = a.GUID
		}
	}
	if flow.manager != nil {
		switch v := expr.Evaluate(initValue(flow.manager.Fields, sn.AllVar), ctx).(type) {
		case expr.Asset:
			all = []uint64{v.GUID}
		case expr.Array:
			for _, item := range v {
				if a, isTag := item.(expr.Asset); isTag {
					all = append(all, a.GUID)
				}
			}
		}
	}
	return byTeam, all, len(byTeam) > 0
}

// FirstSpawns are the map's points that stand in the mode where the spawn manager finds each team's candidates in the first phase
// (SpawnTags), by team, in chunk order; for a mode whose graph writes no spawn tag, the points the searches a graph of the mode's
// closure adds to the manager's candidate lists find (CandidateSearches); false when neither says.
func FirstSpawns(store *graph.Store, names *expr.Names, mode graph.Mode, mapGUID uint64, first int) (map[int][]Point, bool) {
	tags, all, ok := SpawnTags(store, names, mode, mapGUID, first)
	if !ok {
		searches := CandidateSearches(store, names, mode)
		if len(searches) == 0 {
			return nil, false
		}
		out := map[int][]Point{}
		for _, p := range MapPoints(store, mode, mapGUID, first) {
			for team, s := range searches {
				if s.finds(p.Tags) {
					out[team] = append(out[team], p)
				}
			}
		}
		return out, true
	}
	out := map[int][]Point{}
	for _, p := range MapPoints(store, mode, mapGUID, first) {
		for team, tag := range tags {
			if slices.Contains(p.Tags, tag) && !slices.ContainsFunc(all, func(t uint64) bool { return !slices.Contains(p.Tags, t) }) {
				out[team] = append(out[team], p)
			}
		}
	}
	return out, true
}

// Search is a tag search a mode graph fills a team's candidate list with: the points that carry all of All and none of None. Its
// any-of list is left out: the ball modes' is one slot tag of a list the graph draws from (0x1005 n16, RandomInt over the list's
// count), and every point of the team's tag carries one of them (MEASURED d38: the six points of tag 0x310 and the six of 0x341 on
// each of the eight maps of mode 0x20 carry one of 0x42E to 0x433 each).
type Search struct{ All, None []uint64 }

func (s Search) finds(tags []uint64) bool {
	has := func(t uint64) bool { return slices.Contains(tags, t) }
	return len(s.All) > 0 && !slices.ContainsFunc(s.All, func(t uint64) bool { return !has(t) }) && !slices.ContainsFunc(s.None, has)
}

// CandidateSearches are, by team, the searches the graphs of the mode's closure (its graph and every graph those name) add to the
// spawn manager's candidate lists (spawn_manager.candidates: 0xC8F's FindEntities n1 fills team 0's, n2 team 1's), an array add
// (arrayAddClass) of a find_entity_by_tags whose all-of and none-of are constants: the ball modes' graph 0x1005 adds, for each player of
// team 0, the point of a slot tag and tag 0x310 to team 0's list (n15) and, for each of team 1, of 0x341 to team 1's (n20), in place of
// writing mode.spawn_tags (MEASURED d38: the one graph of the install that adds to those lists; its mode, 0x20, names it from 0xF9D).
func CandidateSearches(store *graph.Store, names *expr.Names, mode graph.Mode) map[int]Search {
	sn := names.Spawn()
	_, allOf, noneOf := names.FindEntityFields()
	ctx := expr.BaseContext{W: &expr.Warner{}, N: names}
	out := map[int]Search{}
	seen := map[int]bool{}
	queue := []int{mode.Graph}
	for len(queue) > 0 {
		index := queue[0]
		queue = queue[1:]
		g := store.Graph(index)
		if seen[index] || g == nil {
			continue
		}
		seen[index] = true
		for _, n := range g.Nodes {
			if n == nil || n.Class != arrayAddClass {
				continue
			}
			target, ok := expr.Dynamic(n.Field(stuname.M_out_Array))
			value, _ := n.Field("m_value").(data.Object)
			team := slices.Index(sn.Candidates, target.ID)
			if !ok || target.Scope != expr.EntityScope || team < 0 || value == nil || value["$"] != names.FindEntity() {
				continue
			}
			s := Search{All: expr.Tags(expr.Evaluate(value[allOf], ctx)), None: expr.Tags(expr.Evaluate(value[noneOf], ctx))}
			if _, set := out[team]; !set && len(s.All) > 0 {
				out[team] = s
			}
		}
		refs := make([]int, 0)
		for ref := range g.GraphRefs() {
			refs = append(refs, ref)
		}
		sort.Ints(refs)
		queue = append(queue, refs...)
	}
	return out
}

// FreeSpawns are the map's points that stand in the mode and carry the free-for-all spawn tag (tag.free_spawn), which the
// free-for-all modes' spawn chooser keeps (0xF63 pos 0), in chunk order.
func FreeSpawns(store *graph.Store, names *expr.Names, mode graph.Mode, mapGUID uint64, first int) []Point {
	var out []Point
	tag := names.Spawn().FreeTag
	for _, p := range MapPoints(store, mode, mapGUID, first) {
		if slices.Contains(p.Tags, tag) {
			out = append(out, p)
		}
	}
	return out
}
