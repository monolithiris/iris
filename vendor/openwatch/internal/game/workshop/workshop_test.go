// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/game/workshop"
)

func catalogue(t *testing.T) (*workshop.Catalogue, *graph.Store) {
	t.Helper()
	store := scripttest.Graphs(t)
	cat, err := workshop.LoadCatalogue(store)
	if err != nil {
		t.Fatal(err)
	}
	return cat, store
}

// operators are the condition graph's operator identifiers: the cases of its Switch (STUStatescriptStateSwitch m_caseSubgraphPlugs).
func operators(t *testing.T, store *graph.Store, cat *workshop.Catalogue) []uint64 {
	t.Helper()
	var ops []uint64
	for _, n := range store.Graph(cat.Condition.Graph).Nodes {
		if n.Class != stuname.STUStatescriptStateSwitch {
			continue
		}
		for _, c := range n.Fields[stuname.M_caseSubgraphPlugs].([]any) {
			if op := data.GUID(data.Obj(data.Obj(c)["m_value"])["m_identifier"]); op != 0 { // the 7th case has no value
				ops = append(ops, op)
			}
		}
	}
	return ops
}

func component(store *graph.Store, entity uint32, world runtime.World, log ...func(string, ...any)) *runtime.Component {
	cfg := runtime.Config{Names: scripttest.Names(), Entity: entity, Registry: nodes.New(), Graphs: store, World: world}
	if len(log) > 0 {
		cfg.Log = log[0]
	}
	return runtime.NewComponent(cfg)
}

// The stock action indices stay valid when an install adds entries to its catalogue.
func TestTheCatalogueAndEveryActionGraphAreInTheGraphData(t *testing.T) {
	t.Parallel()
	cat, store := catalogue(t)
	const stockActions = 222
	record, _ := store.Record(guidname.DataActionsAsset)
	actions := data.Lst(record.Fields[stuname.M_actions])
	if len(cat.Actions) != len(actions) || len(cat.Actions) < stockActions {
		t.Fatalf("read %d actions from %d entries, want all entries including the %d stock actions", len(cat.Actions), len(actions), stockActions)
	}
	if last := cat.Actions[stockActions-1]; last.Name != 0x0DE0000000012E88 || last.Graph != 0x3022 {
		t.Errorf("last stock action is %016X graph %04X", last.Name, last.Graph)
	}
	stockWithGraph := 0
	for i, a := range cat.Actions {
		raw := data.Obj(actions[i])
		wantGraph := int(data.GUID(raw["m_graph"]) & 0xFFFFFFFF)
		if a.Index != i || a.Name != data.GUID(raw["m_displayName"]) || a.Graph != wantGraph || len(a.Params) != len(data.Lst(raw["m_params"])) {
			t.Errorf("action %d does not match its catalogue entry", i)
		}
		if a.Graph == 0 {
			continue
		}
		if i < stockActions {
			stockWithGraph++
		}
		if store.Graph(a.Graph) == nil {
			t.Errorf("action %d: graph %04X not in the graph data", a.Index, a.Graph)
		}
	}
	if os.Getenv("OW_WORKSHOP_TABLE") != "" { // recipes/ws1.sh: the action table of docs/WORKSHOP.md
		for _, a := range cat.Actions {
			t.Logf("| %d | `%016X` | `%04X` | %d |", a.Index, a.Name, a.Graph, len(a.Params))
		}
	}
	if stockWithGraph != 211 || len(cat.Events) != 14 || len(cat.Condition.Params) != 3 {
		t.Errorf("stock actions with graph %d, events %d, condition params %d; want 211, 14, 3",
			stockWithGraph, len(cat.Events), len(cat.Condition.Params))
	}
	if store.Graph(cat.Condition.Graph) == nil || cat.Condition.Graph != 0x14A4 {
		t.Errorf("condition graph %04X", cat.Condition.Graph)
	}
}

// Catches: a condition graph that the runtime does not evaluate as a comparison (the operator Switch, the per-operator
// BooleanSwitches, the parameter read STUConfigVarGetCGLogicValue). Over the six operators of 0x14A4 and three pairs (equal, less, greater),
// each pair makes exactly three operators true (==,<=,>= / !=,<,<= / !=,>,>=), and the six operators give six different answers.
func TestTheConditionGraphComparesAsAComparison(t *testing.T) {
	t.Parallel()
	cat, store := catalogue(t)
	x, err := workshop.NewExecutor(cat, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	ops := operators(t, store, cat)
	t.Logf("operators %X", ops)
	comp := component(store, 1, &runtime.BaseWorld{})
	pairs := [][2]float64{{5, 5}, {3, 5}, {5, 3}}
	patterns := map[[3]bool]bool{}
	trueCount := [3]int{}
	for _, op := range ops {
		var p [3]bool
		for i, pr := range pairs {
			p[i] = x.Compare(comp, 0, expr.F32(pr[0]), op, expr.F32(pr[1]))
			if p[i] {
				trueCount[i]++
			}
		}
		t.Logf("operator %016X: equal %v less %v greater %v", op, p[0], p[1], p[2])
		patterns[p] = true
	}
	if trueCount != [3]int{3, 3, 3} || len(patterns) != 6 {
		t.Errorf("true per pair %v (want 3 each), distinct operator answers %d (want 6)", trueCount, len(patterns))
	}
	if left := len(comp.Instances()); left != 0 {
		t.Errorf("%d instances left on the component after the comparisons", left)
	}
}

// fixture is a rule set as testdata holds it: the GameSetup rule tree's fields (event index into 0x154, per condition the
// left/op/right, per action the index into 0x155 and the arguments), values as literals or "event player".
type fixture struct {
	Rules []struct {
		Name       string `json:"name"`
		Event      int    `json:"event"`
		Conditions []struct {
			Left  fixValue `json:"left"`
			Op    string   `json:"op"` // "equal": the operator whose answers are (true, false, false), found in the graph
			Right fixValue `json:"right"`
		} `json:"conditions"`
		Actions []struct {
			Graph int        `json:"graph"` // the action, named by its graph (the index is the catalogue's)
			Args  []fixValue `json:"args"`
		} `json:"actions"`
	} `json:"rules"`
}

type fixValue struct {
	Number      *float64 `json:"number,omitempty"`
	EventPlayer bool     `json:"event_player,omitempty"`
}

func (v fixValue) value() workshop.Value {
	if v.EventPlayer {
		return workshop.EventPlayer{}
	}
	if v.Number != nil {
		return workshop.Literal{V: expr.F32(*v.Number)}
	}
	return workshop.Literal{}
}

// Catches: an executor that does not run a rule end to end: Ongoing - Each Player fires once per player on the false-to-true
// edge of its condition (evaluated through 0x14A4), and its action "Set Global Variable" (graph 0x1367, the catalogue's) runs on
// the statescript runtime and writes the settings entity's variable 0x4933[0] = 0x4933[1]; the rule does not fire again while the
// condition holds, nor while it is false.
func TestAnOngoingEachPlayerRuleSetsAGlobalVariable(t *testing.T) {
	t.Parallel()
	cat, store := catalogue(t)
	raw, err := os.ReadFile(filepath.Join("testdata", "rules_set_global.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	probe, _ := workshop.NewExecutor(cat, store, nil)
	probeComp := component(store, 1, &runtime.BaseWorld{})
	var equal uint64
	for _, op := range operators(t, store, cat) {
		if probe.Compare(probeComp, 0, expr.F32(5), op, expr.F32(5)) && !probe.Compare(probeComp, 0, expr.F32(3), op, expr.F32(5)) &&
			!probe.Compare(probeComp, 0, expr.F32(5), op, expr.F32(3)) {
			equal = op
		}
	}
	var rules []workshop.Rule
	for _, fr := range fx.Rules {
		r := workshop.Rule{Name: fr.Name, Event: fr.Event}
		for _, c := range fr.Conditions {
			r.Conditions = append(r.Conditions, workshop.Condition{Left: c.Left.value(), Op: equal, Right: c.Right.value()})
		}
		for _, a := range fr.Actions {
			act, ok := cat.ActionByGraph(a.Graph)
			if !ok {
				t.Fatalf("no action with graph %04X", a.Graph)
			}
			call := workshop.Call{Action: act.Index}
			for _, v := range a.Args {
				call.Args = append(call.Args, v.value())
			}
			r.Actions = append(r.Actions, call)
		}
		rules = append(rules, r)
	}
	globals := workshop.NewGlobals(&runtime.BaseWorld{}, 0x7F00)
	x, err := workshop.NewExecutor(cat, store, rules)
	if err != nil {
		t.Fatal(err)
	}
	x.Logf = t.Logf
	players := []workshop.Player{{Entity: 0x101, Comp: component(store, 0x101, globals, t.Logf)}, {Entity: 0x102, Comp: component(store, 0x102, globals)}}
	x.Tick(0, players)
	x.Tick(1, players) // the condition still holds: no new firing
	if x.Fired != 2 {
		t.Errorf("%d firings over two ticks for two players, want 2 (one each, on the edge)", x.Fired)
	}
	for _, p := range players {
		if n := len(p.Comp.Instances()); n != 0 {
			t.Errorf("player %08X: %d instances left after the actions", p.Entity, n)
		}
	}
	// Set Global Variable names its variable by opcode 72 over the settings entity: variable 3 is entity variable EntityVarKey(3).
	if got := expr.Float(globals.Vars[expr.EntityVarKey(3)]); got != 42 || len(globals.Vars) != 1 {
		t.Errorf("global variable 3 (entity variable %04X) = %v, want 42; variables written %v", expr.EntityVarKey(3), globals.Vars[expr.EntityVarKey(3)], globals.Vars)
	}
}
