// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/guidname"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

func TestPlayScriptReadsEvaluatedGraphWithOverrides(t *testing.T) {
	const child uint64 = 0x0580000000000321
	selector := data.Object{"$": "STUConfigVarDynamic", "m_identifier": 17}
	node := &graph.Node{Fields: data.Object{"m_graphWithOverridesHandle": selector}}
	value := expr.Map{Items: []expr.MapItem{
		{Key: expr.Asset{GUID: guidname.IdentifierGraphOverridesKey}, Value: expr.Asset{GUID: child}},
		{Key: expr.Asset{GUID: 0x0D80000000004001}, Value: expr.I32(23)},
		{Key: expr.Asset{GUID: 0x0D80000000004002}, Value: false},
		{Key: expr.Asset{GUID: 0x0D80000000004001}, Value: expr.I32(24)},
	}}
	index, overrides, ok := launchGraphIn(node, func(any) expr.Value { return value })
	if !ok || index != 0x321 || len(overrides) != 2 {
		t.Fatalf("launch: graph %X, overrides %v, valid %v", index, overrides, ok)
	}
	for _, v := range overrides {
		if v.Scope != expr.InstanceScope || v.ID == 0x4001 && v.Value != expr.I32(24) || v.ID == 0x4002 && v.Value != false {
			t.Fatalf("override lost its type or last value: %v", v)
		}
	}
}

func TestPlayScriptRejectsInvalidEvaluatedGraph(t *testing.T) {
	node := &graph.Node{Fields: data.Object{"m_graphWithOverridesHandle": data.Object{"$": "STUConfigVarDynamic"}}}
	for _, value := range []expr.Value{nil, expr.Map{}, expr.Map{Items: []expr.MapItem{
		{Key: expr.Asset{GUID: guidname.IdentifierGraphOverridesKey}, Value: expr.Asset{GUID: 0x02E0000000000001}},
	}}} {
		if _, _, ok := launchGraphIn(node, func(any) expr.Value { return value }); ok {
			t.Fatalf("invalid graph was launchable: %v", value)
		}
	}
}

func TestPlayScriptReadsAnEvaluatedPlainGraphReference(t *testing.T) {
	node := &graph.Node{Fields: data.Object{"m_graphWithOverridesHandle": data.Object{"$": "STUConfigVarDynamic"}}}
	index, values, ok := launchGraphIn(node, func(any) expr.Value { return expr.Asset{GUID: 0x0580000000000321} })
	if !ok || index != 0x321 || len(values) != 0 {
		t.Fatalf("plain graph reference: %X, %v, %v", index, values, ok)
	}
}

// Catches: the Talon units' bodies never running the graphs their definitions put in 0xE62's PlayScript slots (0x1D40's
// #9706 = 0xE20 hits and ragdoll, #9711 = 0x1231 hit reactions): a graph with a subscript configuration is a list of pairs
// whose first is (int 0, graph), which the client's PlayScript launches by its fallback and the server dropped.
func TestPlayScriptLaunchesTheGraphOfASubscriptConfiguration(t *testing.T) {
	node := &graph.Node{Fields: data.Object{"m_graphWithOverridesHandle": data.Object{"$": "STUConfigVarDynamic", "m_identifier": 9706}}}
	value := expr.Map{Items: []expr.MapItem{{Key: expr.I32(0), Value: expr.Asset{GUID: 0x0580000000000E20}}}}
	index, values, ok := launchGraphIn(node, func(any) expr.Value { return value })
	if !ok || index != 0xE20 || len(values) != 0 {
		t.Fatalf("subscript configuration: graph %X, values %v, valid %v; want 0xE20 with none", index, values, ok)
	}
	for _, bad := range []expr.Value{
		expr.Map{Items: []expr.MapItem{{Key: expr.I32(0), Value: expr.Asset{GUID: 0x02E0000000000001}}}},
		expr.Map{Items: []expr.MapItem{{Key: expr.I32(1), Value: expr.Asset{GUID: 0x0580000000000E20}}}},
	} {
		if _, _, ok := launchGraphIn(node, func(any) expr.Value { return bad }); ok {
			t.Errorf("%v was launchable", bad)
		}
	}
}
