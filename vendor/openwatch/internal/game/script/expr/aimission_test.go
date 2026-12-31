// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

// missionCtx knows one AI mission record.
type missionCtx struct {
	*classCtx
	guid   uint64
	record data.Object
}

func (c missionCtx) AIMission(mission uint64) (data.Object, bool) {
	return c.record, mission == c.guid
}

// The mission record's three scripts as Storm Rising's 0x0308000000000001 holds them (DATA): the common script 0x197B with a
// target tag, the specific script 0x194D with none, the flow script 0x1954 with a nested graph.
var stormMission = data.Object{
	"$": expr.AIMissionClass,
	"m_missionCommonScript": map[string]any{"$": "STUStatescriptGraphWithOverrides", "m_graph": "0x058000000000197B", "m_overrides": []any{
		map[string]any{"$": "STUStatescriptSchemaEntry", "m_decl": "0x0D80000000003B1A",
			"m_value": map[string]any{"$": "STUConfigVarTargetTag", "m_targetTag": "0x0D60000000000693", "m_resourceKey": nil}},
	}},
	"m_missionSpecificScript": map[string]any{"$": "STUStatescriptGraphWithOverrides", "m_graph": "0x058000000000194D"},
	"m_missionFlowScript": map[string]any{"$": "STUStatescriptGraphWithOverrides", "m_graph": "0x0580000000001954", "m_overrides": []any{
		map[string]any{"$": "STUStatescriptSchemaEntry", "m_decl": "0x0D8000000000467F", "m_value": map[string]any{
			"$": "STUConfigVarGraphWithOverrides", "m_graphWithOverrides": map[string]any{"m_graph": "0x0580000000001279"}}},
	}},
}

// Catches: the mode graph 0x19A3's three PlayScripts launching nothing. Each selector gives its own field of the mission record
// that m_mission names (the loader's STUConfigVarAIMission), as the graph with its schema values a PlayScript's handle takes;
// a mission the context does not know gives no value.
func TestAMissionScriptSelectorGivesItsFieldOfTheMission(t *testing.T) {
	ctx := missionCtx{classCtx: newClassCtx(), guid: 0x0308000000000001, record: stormMission}
	mission := map[string]any{"$": "STUConfigVarAIMission", "m_mission": "0x0308000000000001", "m_resourceKey": nil}
	graphOf := func(class string, c expr.Context) expr.Value {
		v := expr.Evaluate(expr.Config{"$": class, "m_mission": mission}, c)
		m, ok := v.(expr.Map)
		if !ok {
			return v
		}
		return m.Get(expr.Asset{GUID: guidname.IdentifierGraphOverridesKey})
	}
	for class, want := range map[string]uint64{
		expr.MissionCommonScriptClass: 0x058000000000197B, expr.MissionSpecificScriptClass: 0x058000000000194D,
		expr.MissionFlowScriptClass: 0x0580000000001954,
	} {
		if got := graphOf(class, ctx); got != (expr.Asset{GUID: want}) {
			t.Errorf("%s: %v, want graph %#x", class, got, want)
		}
	}
	common := expr.Evaluate(expr.Config{"$": expr.MissionCommonScriptClass, "m_mission": mission}, ctx).(expr.Map)
	if got := common.Get(expr.Asset{GUID: 0x0D80000000003B1A}); got != (expr.Asset{GUID: 0x0D60000000000693}) {
		t.Errorf("the common script's schema value 0x3B1A: %v", got)
	}
	flow := expr.Evaluate(expr.Config{"$": expr.MissionFlowScriptClass, "m_mission": mission}, ctx).(expr.Map)
	if card, ok := flow.Get(expr.Asset{GUID: 0x0D8000000000467F}).(expr.Map); !ok ||
		card.Get(expr.Asset{GUID: guidname.IdentifierGraphOverridesKey}) != (expr.Asset{GUID: 0x0580000000001279}) {
		t.Errorf("the flow script's first card: %v", flow.Get(expr.Asset{GUID: 0x0D8000000000467F}))
	}
	if got := graphOf(expr.MissionFlowScriptClass, missionCtx{classCtx: newClassCtx(), guid: 0x0308000000000002}); got != nil {
		t.Errorf("an unknown mission: %v, want no value", got)
	}
}

// Catches: a graph-with-overrides schema value that is a list reaching the graph as its first item. The client's maker takes each
// entry by reference, so Storm Rising's card wrapper 0x1279 hands its objective 0x19C7 the whole task list
// 0x46E1, which the objective's tasks index (#18145[k]).
func TestAGraphWithOverridesKeepsAListValueWhole(t *testing.T) {
	cfg := expr.Config{"$": expr.GraphWithOverridesClass, "m_graphWithOverrides": map[string]any{"m_graph": "0x05800000000019C7", "m_overrides": []any{
		map[string]any{"m_decl": "0x0D800000000046E1", "m_value": map[string]any{"$": "STUConfigVarArray", "m_configVars": []any{
			map[string]any{"$": "STUConfigVarInt", "m_value": 7},
		}}},
	}}}
	m := expr.Evaluate(cfg, newClassCtx()).(expr.Map)
	if list, ok := m.Get(expr.Asset{GUID: 0x0D800000000046E1}).(expr.Array); !ok || len(list) != 1 {
		t.Errorf("the task list reached the graph as %v", m.Get(expr.Asset{GUID: 0x0D800000000046E1}))
	}
}
