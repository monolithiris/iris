// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// tagWorld knows the tags of its entities (runtime.Directory).
type tagWorld struct {
	runtime.BaseWorld
	tags map[uint32]map[uint64]bool
}

func (w *tagWorld) Tagged(tag uint64) []uint32 {
	var out []uint32
	for e := uint32(1); e <= uint32(len(w.tags)); e++ {
		if w.tags[e][tag] {
			out = append(out, e)
		}
	}
	return out
}

func (w *tagWorld) TagsOf(e uint32) (map[uint64]bool, bool) { t, ok := w.tags[e]; return t, ok }

// Catches a tag spec (STUConfigVarFindEntities) ignoring its m_filter when it names tags: the stock tag-spec value runs the tag
// query, which hands every tagged entity to the spec's filter.
func TestATagSpecFiltersItsTaggedEntities(t *testing.T) {
	t.Parallel()
	const tagA, tagB, varA, varB = 0x1000, 0x2000, 7101, 7102
	world := &tagWorld{tags: map[uint32]map[uint64]bool{1: {tagA: true, tagB: true}, 2: {tagA: true}, 3: {tagB: true}}}
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0xA0000100, World: world, Registry: New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: varA}, true, uint64(tagA))
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: varB}, true, uint64(tagB))
	spec := data.Object{"$": tagSpecClass, stuname.M_acceptTargetTags: data.Object(dynVar(varA))}
	if got, ok := tagSpecEntities(inst, spec); !ok || len(got) != 2 {
		t.Fatalf("tag spec without a filter: %v %v, want [1 2]", got, ok)
	}
	spec["m_filter"] = data.Object{"$": "STUConfigVarFilter", stuname.M_rejectTargetTags: data.Object(dynVar(varB))}
	if got, ok := tagSpecEntities(inst, spec); !ok || len(got) != 1 || got[0] != 2 {
		t.Fatalf("tag spec with a filter that drops tag B: %v %v, want [2]", got, ok)
	}
}

// nl5 census: a tag spec read as a value (0C7A's ArrayAdd/0A6BE10E, the mode's 0F4A) is the list of its entities in any world
// , not null.
func TestATagSpecReadAsAValueIsItsEntities(t *testing.T) {
	t.Parallel()
	const tagA, varA = 0x1000, 7101
	world := &tagWorld{tags: map[uint32]map[uint64]bool{1: {tagA: true}, 2: {tagA: true}, 3: {}}}
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0xA0000100, World: world, Registry: New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: varA}, true, uint64(tagA))
	got, _ := world.Native(expr.Config{"$": tagSpecClass, stuname.M_acceptTargetTags: data.Object(dynVar(varA))}, inst).(expr.Array)
	if len(got) != 2 {
		t.Fatalf("tag spec as a value = %v, want [1 2]", got)
	}
}

// flagTagWorld knows its entities' tags and their filter flags (runtime.FlagDirectory).
type flagTagWorld struct {
	tagWorld
	flags map[uint32]uint32
}

func (w *flagTagWorld) WithFlags(mask uint32) []uint32 {
	var out []uint32
	for e := uint32(1); e <= uint32(len(w.flags)); e++ {
		if w.flags[e]&mask != 0 {
			out = append(out, e)
		}
	}
	return out
}
func (w *flagTagWorld) FlagsOf(e uint32) uint32 { return w.flags[e] }

// A tag spec with no tag but a filter of flags tests the filter's condition on each body it finds, with the body as the candidate
// (param 8), as it does for a tagged one. Lockdown's 0xF4A n457 names the PlayerKind bodies (accept 0x40000) of the winning team that
// are in the round's snapshot v7300 (ArrayContains(v7300, param 8), as here). Catches: the flag-only branch testing the masks alone,
// so Lockdown went to every living player on both teams.
func TestAFlagOnlyTagSpecTestsItsFiltersCondition(t *testing.T) {
	t.Parallel()
	const playerKind, snapshot = 0x40000, 7300
	world := &flagTagWorld{tagWorld: tagWorld{tags: map[uint32]map[uint64]bool{1: {}, 2: {}, 3: {}, 4: {}}},
		flags: map[uint32]uint32{1: playerKind | 1, 2: playerKind | 1, 3: playerKind | 1, 4: 1}}
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0xA0000100, World: world, Registry: New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: snapshot}, true, expr.Array{expr.Entity{ID: 1}, expr.Entity{ID: 3}})
	var spec data.Object
	if err := data.Decode([]byte(`{"$": "STUConfigVarFindEntities", "m_filter": {"$": "STUConfigVarFilter", "m_acceptBitmask": 262144,
		"m_condition": {"$": "STUConfigVarArrayContains", "m_array": {"$": "STUConfigVarDynamic", "m_global": 0, "m_identifier": 7300},
			"m_value": {"$": "STUConfigVarExpressionTyped", "m_configVars": null, "m_expression": {"$": "STUConfigVarExpressionData",
				"m_dynamicVars": [{"$": "STUConfigVarDynamic", "m_global": 0, "m_identifier": 8}], "m_floatLiterals": null,
				"m_fragments": null, "m_opcodes": [13, 0, 0]}}}}}`), &spec); err != nil {
		t.Fatal(err)
	}
	if got, ok := tagSpecEntities(inst, spec); !ok || !slices.Equal(got, []uint32{1, 3}) {
		t.Fatalf("flag-only tag spec with a condition: %v %v, want [1 3]", got, ok)
	}
}
