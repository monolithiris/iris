// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// EntityLister is a world that runs the one-shot search of STUStatescriptActionFindEntities (client 0xcb8ec0): one run each time
// the node is reached. The candidates are the entities with the tags, or with no tag list all of them (HYPOTHESIS: those with a
// component 0x19, the set 0xb4a870 walks; refuted if that function lists another component). The filter (its masks, condition
// and tag lists: driver.FilterTest) then takes some away. The search has no radius, line of sight, order or limit.
type EntityLister interface {
	// ListEntities lists the entities in the world's order. hasTags says the node names a tag list; without one every entity the
	// world knows is a candidate. A nil filter takes all. listed is false when the world has no answer (no host), and
	// collectEntities reads the search itself.
	ListEntities(inst *runtime.Instance, tags TagFilter, hasTags bool, filter data.Object) (entities []uint32, listed bool)
}

// listedEntities asks the lister for a node's search: any of m_acceptTargetTags, all of m_requireTargetTags, none of
// m_rejectTargetTags, as they read now. The list takes the place of whatever the out variable held.
func listedEntities(lister EntityLister, inst *runtime.Instance, node *graph.Node) (expr.Array, bool) {
	tags := TagFilter{
		Any: expr.Tags(inst.EvalFieldOf(node.Class, node.Fields, stuname.M_acceptTargetTags, nil, false)), All: expr.Tags(inst.EvalFieldOf(node.Class, node.Fields, stuname.M_requireTargetTags, nil, false)),
		None: expr.Tags(inst.EvalFieldOf(node.Class, node.Fields, stuname.M_rejectTargetTags, nil, false)),
	}
	hasTags := node.Fields[stuname.M_acceptTargetTags] != nil || node.Fields[stuname.M_requireTargetTags] != nil ||
		node.Fields[stuname.M_rejectTargetTags] != nil
	filter, _ := node.Fields["m_filter"].(data.Object)
	entities, listed := lister.ListEntities(inst, tags, hasTags, filter)
	if !listed {
		return nil, false
	}
	return entityArray(entities), true
}

// TaggedBy are the entities of a directory that pass the tag lists, for STUConfigVarFindEntities and the tags of the one-shot
// search: runtime.TaggedBy's reading.
func TaggedBy(dir runtime.Directory, f TagFilter) []uint32 {
	if t, ok := dir.(interface {
		TaggedBy(anyOf, allOf, noneOf []uint64) []uint32
	}); ok { // the same reading with no map per entity (modescript.World)
		return t.TaggedBy(f.Any, f.All, f.None)
	}
	return runtime.TaggedBy(dir, f.Any, f.All, f.None)
}
