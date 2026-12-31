// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"openwatch/internal/game/script/data"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu/stuname"
)

// The classes whose value is a graph with its schema values as a map (STUConfigVarGraphWithOverrides, STUConfigVarGraphWithSubscriptConfiguration), and the AI fire-control
// question STUConfigVarAICanSeeTarget. All three are evaluated here; none asks the host for more than an entity lookup.

// GraphWithOverridesClass is STUConfigVarGraphWithOverrides {m_graphWithOverrides: STUStatescriptGraphWithOverrides}: a graph with its schema overrides as a
// map. hands its field (+0x10) to, which fails (no value) when the graph (+8, m_graph) is 0, else makes a
// map whose first pair is and then, in order, one
// pair per schema entry of m_overrides (key +0x10 = m_decl, config var +0x18 = m_value): the entry's value by reference (CODE,
// : the config var's vt+0x28, so a list stays whole), or the int 0 when it has no config
// var or that gives no value (PROVEN gp1).
// The value is read as a reference: a list stays
// the whole list. Earthshatter's knock-down launch (0xBE n116) hands 0x224E its tags as the list [0x654], which 0x224E n155 tests
// with ArrayContains; the first item alone failed it and Storm, Earth and Fire never fired (INFERRED from the data and that test).
const GraphWithOverridesClass = stuname.STUConfigVarGraphWithOverrides

// AIRecordEngagedClass is STUConfigVarAICanSeeTarget {m_target, m_perceiver}: whether the AI fire control (component 70) of m_perceiver holds
// m_target with record state 1.
const AIRecordEngagedClass = stuname.STUConfigVarAICanSeeTarget

// AISightAsker is a context that knows what an AI controller sees: whether perceiver sees target; false in the second result for
// a perceiver it does not know.
type AISightAsker interface {
	AICanSee(perceiver, target uint32) (seen, known bool)
}

// lineSegmentDistanceClass is STUConfigVarGetDistanceToLineSegment {m_sourcePoint, m_lineSegmentStart, m_lineSegmentEnd}: a
// Detonator's distance to the payload's length (0xD8D n30). Unanswered it read as 0 and the unit blew up where it spawned.
const lineSegmentDistanceClass = "STUConfigVarGetDistanceToLineSegment"

// lineSegmentDistance is STUConfigVarGetDistanceToLineSegment's evaluator (slot 4, fields +0x10 m_lineSegmentStart
// m_lineSegmentStart, +0x18 m_lineSegmentEnd m_lineSegmentEnd, +0x20 m_sourcePoint m_sourcePoint, each through the vector evaluator):
// CODE. The way is start - end; under 1.1754944e-36 squared the evaluator answers nothing (al = 0,
// ); else the point's projection on the unit way from the end is held to the end below 0 and to
// the start past the length, and the distance is from that point to the source point, in three dimensions
// , in float32; the client takes its roots by rsqrt and one Newton step, the server by the root itself.
func lineSegmentDistance(point, start, end Vec3) (float64, bool) {
	dx, dy, dz := F32(start.X-end.X), F32(start.Y-end.Y), F32(start.Z-end.Z)
	length2 := F32(F32(F32(dx*dx)+F32(dy*dy)) + F32(dz*dz))
	if !(length2 >= 1.1754944e-36) {
		return 0, false
	}
	length := F32(root(length2))
	ux, uy, uz := F32(dx/length), F32(dy/length), F32(dz/length)
	t := F32(F32(F32((point.X-end.X)*ux)+F32((point.Y-end.Y)*uy)) + F32((point.Z-end.Z)*uz))
	cx, cy, cz := F32(end.X+t*ux), F32(end.Y+t*uy), F32(end.Z+t*uz)
	switch {
	case !(t >= 0):
		cx, cy, cz = end.X, end.Y, end.Z
	case t > length:
		cx, cy, cz = start.X, start.Y, start.Z
	}
	return F32(root(squares(F32(cx-point.X), F32(cy-point.Y), F32(cz-point.Z)))), true
}

// GraphEntriesClass is STUConfigVarGraphWithSubscriptConfiguration {m_subscriptConfiguration: STUStatescriptGraphWithSubscriptConfiguration inline at +0x10}. hands the inline struct to
// (PROVEN gp4), whose layout is: +0x00 m_inputs (entries: key id +0x10, config var +0x18, as the schema entries
// of GraphWithOverridesClass), +0x10 m_outputs (pairs of ids +0x10/+0x20), +0x20 m_graphVar (the graph config var,
// STUConfigVarStatescriptGraph), +0x28 m_jitCompiled. It evaluates m_graphVar (vt+0x20)
// to an id; 0 (also an unset var) fails: no value. Else clears the output to an empty map (kind 0xc)
// and appends a pair whose value is the graph id: a pair appends starts as (int 0, int 0)
// (both zeroed kind-2 values), so the first pair is (int 0, graph), unlike GraphWithOverridesClass's 0x4065 key. Then per
// entry: a pair (the entry's key id, its value: vt+0x28 of the config var, int 0 when it gives none), and a pair
// (bool: the guarded evaluation re-armed its watch, bool: the graph's schema entry with that key (graph +0x158, entry
// +0x10) has its byte +0x20 set); an entry whose schema byte is set is evaluated through instead (the same
// vt+0x28, guarded by the instance's watch flag +0xe0/+0x148 +0x10). When m_outputs is not empty: a pair (the id
// 0x0D80000000006DF6, the id at +0x20 of the evaluation's first argument), then per element (id +0x10, id +0x20).
// The 1.74 data (graph cache d59: 623 instances) holds no entry and no m_outputs element in any instance, so every value
// the game asks for is the single pair (int 0, graph); the server writes the entries' pairs with both bools false (the
// server keeps no watch flags and no schema bytes; HYPOTHESIS, unreachable in this data) and leaves the m_outputs tail
// out (its first argument's +0x20 id is not derived; unreachable in this data, guarded by its test).
// The graphs' schema (STUStatescriptGraph m_subscriptConfiguration at +0x158 = STUStatescriptSubscriptConfigurationDefinition {m_inputs: STUStatescriptSubscriptConfigurationDefinition_InputEntry {m_dstDecl key,
// m_defaultValue, m_pullValueAlways byte +0x20}}) is not in the server's graph cache: of the 44 graphs 6DF07EE5 entries name, 193
// schema entries have m_pullValueAlways 0 and one is 1. A context
// that knows the schema answers through SchemaFlagger; without it every flag is false (wrong only for that key).
const GraphEntriesClass = stuname.STUConfigVarGraphWithSubscriptConfiguration

// SchemaFlagger is a context that knows a graph's schema entries: whether the entry of key in graph has its m_pullValueAlways set.
type SchemaFlagger interface {
	SchemaFlag(graph, key uint64) bool
}

// graphWithOverrides is GraphWithOverridesClass's value: nil when the graph is unset.
func graphWithOverrides(o Config, ctx Context) Value {
	g := data.Obj(o[stuname.M_graphWithOverrides])
	if g == nil {
		return nil
	}
	graph := data.GUID(g["m_graph"])
	if graph == 0 || graph == ^uint64(0) {
		return nil
	}
	items := []MapItem{{Key: Asset{guidname.IdentifierGraphOverridesKey}, Value: Asset{graph}}}
	for _, e := range data.Lst(g[stuname.M_overrides]) {
		entry := data.Obj(e)
		if entry == nil {
			continue
		}
		v := EvaluateRef(entry["m_value"], ctx)
		if v == nil {
			v = I32(0)
		}
		items = append(items, MapItem{Key: Asset{data.GUID(entry[stuname.M_decl])}, Value: v})
	}
	return Map{Items: items}
}

// graphEntries is GraphEntriesClass's value: nil when the graph is unset.
func graphEntries(o Config, ctx Context) Value {
	s := data.Obj(o[stuname.M_subscriptConfiguration])
	if s == nil {
		return nil
	}
	var graph uint64
	switch v := Evaluate(s[stuname.M_graphVar], ctx).(type) {
	case Asset:
		graph = v.GUID
	}
	if graph == 0 || graph == ^uint64(0) {
		return nil
	}
	items := []MapItem{{Key: I32(0), Value: Asset{graph}}}
	for _, e := range data.Lst(s[stuname.M_inputs]) {
		entry := data.Obj(e)
		if entry == nil {
			continue
		}
		v := EvaluateRef(entry["m_value"], ctx)
		if v == nil {
			v = I32(0)
		}
		key := data.GUID(entry[stuname.M_decl])
		flagged := false
		if f, ok := ctx.(SchemaFlagger); ok {
			flagged = f.SchemaFlag(graph, key)
		}
		items = append(items, MapItem{Key: Asset{key}, Value: v}, MapItem{Key: false, Value: flagged})
	}
	return Map{Items: items}
}
