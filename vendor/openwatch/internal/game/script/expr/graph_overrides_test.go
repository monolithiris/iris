// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: STUConfigVarGraphWithOverrides losing its graph pair, an override, the order, or the int 0 the stock
// evaluator writes for an override that gives no value; and answering a map for an unset graph.
func TestClass9DB46B98IsAMapOfGraphAndOverrides(t *testing.T) {
	for hero, cfg := range harvest(t, expr.GraphWithOverridesClass, 3) {
		g := data.Obj(cfg[stuname.M_graphWithOverrides])
		v := expr.Evaluate(cfg, newClassCtx())
		if guid := data.GUID(g["m_graph"]); guid == 0 || guid == ^uint64(0) {
			if v != nil {
				t.Fatalf("%s: unset graph gave %v", hero, v)
			}
			continue
		}
		got, ok := v.(expr.Map)
		if !ok {
			t.Fatalf("%s: not a map: %v (graph %v)", hero, v, g["m_graph"])
		}
		entries := data.Lst(g[stuname.M_overrides])
		if len(got.Items) != len(entries)+1 {
			t.Fatalf("%s: %d items, want %d", hero, len(got.Items), len(entries)+1)
		}
		if got.Items[0] != (expr.MapItem{Key: expr.Asset{GUID: guidname.IdentifierGraphOverridesKey}, Value: expr.Asset{GUID: data.GUID(g["m_graph"])}}) {
			t.Fatalf("%s: first pair %v", hero, got.Items[0])
		}
		for i, e := range entries {
			if k := got.Items[i+1].Key; k != (expr.Asset{GUID: data.GUID(data.Obj(e)[stuname.M_decl])}) {
				t.Fatalf("%s: entry %d key %v", hero, i, k)
			}
		}
	}
	empty := expr.Config{"$": expr.GraphWithOverridesClass, stuname.M_graphWithOverrides: map[string]any{"$": "STUStatescriptGraphWithOverrides",
		stuname.M_overrides: []any{map[string]any{"$": "STUStatescriptSchemaEntry", stuname.M_decl: "0x0D800000000000D7"}}}}
	if v := expr.Evaluate(empty, newClassCtx()); v != nil {
		t.Fatalf("unset graph: %v, want no value", v)
	}
	empty[stuname.M_graphWithOverrides].(map[string]any)["m_graph"] = "0x058000000000224E"
	got, _ := expr.Evaluate(empty, newClassCtx()).(expr.Map)
	if len(got.Items) != 2 || got.Items[1].Value != 0 {
		t.Fatalf("override without a config var: %v, want the int 0", got.Items)
	}
}

// Catches: an override whose value is a list (STUConfigVarArray) reaching the launched graph as its first item. Earthshatter's
// knock-down launch (0xBE n111/n116) hands 0x224E its tags as #1017 = [0x654]; 0x224E n155 tests "#510 contains 0x654" to
// raise the victim's #1643, which Storm, Earth and Fire's criterion (0xBE n75) reads. The map takes each override's reference
// , so a list stays a list.
func TestAGraphOverrideKeepsAListWhole(t *testing.T) {
	cfg := expr.Config{"$": expr.GraphWithOverridesClass, stuname.M_graphWithOverrides: map[string]any{"$": "STUStatescriptGraphWithOverrides",
		"m_graph": "0x058000000000224E",
		stuname.M_overrides: []any{map[string]any{"$": "STUStatescriptSchemaEntry", stuname.M_decl: "0x0D800000000003F9",
			"m_value": map[string]any{"$": stuname.STUConfigVarArray, "m_configVars": []any{
				map[string]any{"$": "STUConfigVarIdentifier", "m_identifier": "0x0D80000000000654"}}}}}}}
	got, _ := expr.Evaluate(cfg, newClassCtx()).(expr.Map)
	if len(got.Items) != 2 {
		t.Fatalf("items %v, want the graph and one override", got.Items)
	}
	list, ok := got.Items[1].Value.(expr.Array)
	if !ok || len(list) != 1 || !expr.Equal(list[0], expr.Asset{GUID: 0x0D80000000000654}) {
		t.Fatalf("override value %#v, want the list [0x654]", got.Items[1].Value)
	}
}

// Catches: STUConfigVarAICanSeeTarget giving no value or true: the server holds no component-70 records.
func TestClassD379F515IsFalseWithoutAIRecords(t *testing.T) {
	for hero, cfg := range harvest(t, expr.AIRecordEngagedClass, 2) {
		if v := expr.Evaluate(cfg, newClassCtx()); v != false {
			t.Fatalf("%s: %v, want false", hero, v)
		}
	}
}

type seesContext struct {
	expr.Context
	seen, known bool
}

func (c seesContext) AICanSee(perceiver, target uint32) (bool, bool) { return c.seen, c.known }

// Catches: an AI that can never see its target (Uprising's ambush 0xEB6 waits on it): the host's answer is the value.
func TestClassD379F515IsTheHostsAnswerWhereItHasOne(t *testing.T) {
	cfg := expr.Config{"$": expr.AIRecordEngagedClass}
	if v := expr.Evaluate(cfg, seesContext{newClassCtx(), true, true}); v != true {
		t.Errorf("seen: %v", v)
	}
	if v := expr.Evaluate(cfg, seesContext{newClassCtx(), true, false}); v != false {
		t.Errorf("a perceiver the host does not know: %v", v)
	}
}

// Catches: STUConfigVarGraphWithSubscriptConfiguration answering anything but (int 0, graph) first, a value for an unset graph,
// or losing an entry's pair and its flag pair; and the 1.74 data growing an m_outputs element (whose tail the server leaves
// out) or an entry.
func TestClass6DF07EE5IsTheGraphAfterAnIntZero(t *testing.T) {
	store := scripttest.Graphs(t)
	seen, withEntries := 0, map[uint64]bool{}
	{
		for _, idx := range store.Indexes() {
			g := store.Graph(idx)
			if g == nil {
				continue
			}
			for _, n := range g.Nodes {
				if n == nil {
					continue
				}
				walkConfigs(map[string]any(n.Fields), func(o map[string]any) {
					if o["$"] != expr.GraphEntriesClass {
						return
					}
					seen++
					s := data.Obj(o[stuname.M_subscriptConfiguration])
					if len(data.Lst(s[stuname.M_outputs])) > 0 {
						t.Fatalf("graph %d: "+stuname.M_outputs+" now present: %v", idx, s[stuname.M_outputs])
					}
					graph := data.GUID(data.Obj(s[stuname.M_graphVar])["m_graph"])
					entries := data.Lst(s[stuname.M_inputs])
					if len(entries) > 0 {
						withEntries[graph] = true
					}
					if graph == 0 || graph == ^uint64(0) {
						if v := expr.Evaluate(expr.Config(o), newClassCtx()); v != nil {
							t.Fatalf("graph %d: unset graph gave %v", idx, v)
						}
						return
					}
					got, ok := expr.Evaluate(expr.Config(o), newClassCtx()).(expr.Map)
					if !ok || len(got.Items) != 1+2*len(entries) || got.Items[0] != (expr.MapItem{Key: expr.I32(0), Value: expr.Asset{GUID: graph}}) {
						t.Fatalf("graph %d: %v, want (int 0, %#x) and %d entry pairs", idx, got, graph, len(entries))
					}
					for i, e := range entries {
						if k := got.Items[1+2*i].Key; k != (expr.Asset{GUID: data.GUID(data.Obj(e)[stuname.M_decl])}) {
							t.Fatalf("graph %d: entry %d key %v", idx, i, k)
						}
					}
				})
			}
		}
	}
	if seen == 0 {
		t.Fatal("no " + stuname.STUConfigVarGraphWithSubscriptConfiguration + " in the graphs")
	}
	t.Logf("%d instances; graphs named with entries: %d", seen, len(withEntries))
	for g := range withEntries {
		t.Logf("entries-graph %#016x", g)
	}
	cfg := expr.Config{"$": expr.GraphEntriesClass, stuname.M_subscriptConfiguration: map[string]any{"$": stuname.STUStatescriptGraphWithSubscriptConfiguration,
		stuname.M_graphVar: map[string]any{"$": stuname.STUConfigVarStatescriptGraph, stuname.M_jitPtr: 0, "m_resourceKey": nil},
		stuname.M_inputs:   []any{map[string]any{stuname.M_decl: "0x0D800000000000D7"}}}}
	if v := expr.Evaluate(cfg, newClassCtx()); v != nil {
		t.Fatalf("unset graph: %v, want no value", v)
	}
	cfg[stuname.M_subscriptConfiguration].(map[string]any)[stuname.M_graphVar].(map[string]any)["m_graph"] = "0x058000000000224E"
	got, _ := expr.Evaluate(cfg, newClassCtx()).(expr.Map)
	want := []expr.MapItem{{Key: expr.I32(0), Value: expr.Asset{GUID: guidname.GraphChargeAnim}},
		{Key: expr.Asset{GUID: guidname.IdentifierDuration}, Value: expr.I32(0)}, {Key: false, Value: false}}
	if len(got.Items) != len(want) {
		t.Fatalf("entry: %v, want %v", got.Items, want)
	}
	for i := range want {
		if got.Items[i] != want[i] {
			t.Fatalf("entry pair %d: %v, want %v", i, got.Items[i], want[i])
		}
	}
}
