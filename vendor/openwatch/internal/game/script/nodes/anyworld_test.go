// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// plainWorld is a world with no list of its entities (no runtime.Directory): a hero body's or a made entity's as the nodes see it.
type plainWorld struct {
	sentWorld
	to     []uint32
	listed []uint32
}

func (w *plainWorld) SendMessage(target uint32, _ uint64, _ *runtime.Params, _ uint32) {
	w.to = append(w.to, target)
}

func (w *plainWorld) ListEntities(*runtime.Instance, nodes.TagFilter, bool, data.Object) ([]uint32, bool) {
	return w.listed, true
}

// Catches: a list a body's or a made entity's graph sends a game message to reached its first entity alone (a knowsEntities gate).
// The client's execute walks the list and has no world test.
func TestAGameMessageGoesToEveryOneOfAListInAnyWorld(t *testing.T) {
	t.Parallel()
	w := &plainWorld{}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, "STUStatescriptActionSendGameMessage", `, "m_gameMessage": `+messageCfg(0x0C4F)+`, "m_targets": `+dynamicVar(20)))
	writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}, expr.Entity{ID: attacker}})
	inst.State(0).Begin(0)
	if !slices.Equal(w.to, []uint32{bystander, attacker}) {
		t.Errorf("message went to %08X, want both of the list", w.to)
	}
}

// Catches: the entity search STUStatescriptActionFindEntities did nothing in a body's or a made entity's world (whenEntities): Lucio's 0776 n60 left #468
// (the enemy its n57 line is about) empty, Cassidy's 01EC n17 its #1777. INFERRED: the class's use in the client has no world test.
func TestTheEntitySearchWritesItsListInAnyWorld(t *testing.T) {
	t.Parallel()
	w := &plainWorld{listed: []uint32{bystander, attacker}}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, stuname.STUStatescriptActionFindEntities, `, "m_out_Entities": `+dynamicVar(468)+`, "m_filter": {"$": "STUConfigVarFilter", "m_acceptBitmask": 1}`))
	inst.State(0).Begin(0)
	v := inst.FindVar(expr.InstanceScope, 468, false)
	if v == nil {
		t.Fatal("#468 not written")
	}
	if got := expr.Entities(v.Value()); !slices.Equal(got, w.listed) {
		t.Errorf("#468 = %08X, want %08X", got, w.listed)
	}
}

type taggedSearchWorld struct {
	plainWorld
	tagged    []uint32
	gotTags   nodes.TagFilter
	gotFilter data.Object
}

func (w *taggedSearchWorld) TaggedEntities(nodes.TagFilter) []uint32 { return w.tagged }

func (w *taggedSearchWorld) ListEntities(_ *runtime.Instance, tags nodes.TagFilter, tagged bool, filter data.Object) ([]uint32, bool) {
	if !tagged {
		return nil, false
	}
	w.gotTags, w.gotFilter = tags, filter
	return w.listed, true
}

func TestAFindEntitiesStateFiltersItsTaggedEntities(t *testing.T) {
	t.Parallel()
	const tag = 0x0D600000000004A8
	w := &taggedSearchWorld{
		plainWorld: plainWorld{listed: []uint32{bystander}},
		tagged:     []uint32{attacker, bystander},
	}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, stuname.STUStatescriptStateFindEntities, `, "m_out_Entities": `+dynamicVar(468)+
			`, "m_acceptTargetTags": `+dynamicVar(469)+`, "m_filter": {"$": "STUConfigVarFilter", "m_acceptBitmask": 1}`))
	writeVar(inst, 469, expr.Asset{GUID: tag})
	inst.State(0).Begin(0)
	v := inst.FindVar(expr.InstanceScope, 468, false)
	if v == nil {
		t.Fatal("the tagged state did not write its list")
	}
	if got := expr.Entities(v.Value()); !slices.Equal(got, w.listed) {
		t.Fatalf("found %08X, want only the tagged entity that passed its filter %08X", got, w.listed)
	}
	if !slices.Equal(w.gotTags.Any, []uint64{tag}) || w.gotFilter["$"] != "STUConfigVarFilter" {
		t.Fatalf("search got tags %v and filter %v", w.gotTags, w.gotFilter)
	}
}
