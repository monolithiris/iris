// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// The rigs the node classes' tests run in: graphs written as the graph data's JSON, and components that run them.

const (
	victim    uint32 = 0x80000300
	attacker  uint32 = 0x80000010
	bystander uint32 = 0x80000301
)

// node is a node's JSON at a position; state is its m_states index, -1 for none.
func node(pos, state int, class, fields string) string {
	st, isState := "null", 0
	if state >= 0 {
		st, isState = fmt.Sprint(state), 1
	}
	return fmt.Sprintf(`{"pos": %d, "class": %q, "uid": %d, "rid": %d, "remote": -1, "state": %s, "client_only": 0,
		"server_only": 0, "fields": {"m_isState": %d%s}}`, pos, class, pos, pos, st, isState, fields)
}

// graphJSON is a graph record: its index, its states and entries by node position, its nodes.
func graphJSON(index int, states, entries []int, nodeList ...string) string {
	list := func(xs []int) string {
		parts := make([]string, len(xs))
		for i, x := range xs {
			parts[i] = fmt.Sprint(x)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return fmt.Sprintf(`{"index": %d, "fields": {}, "states": %s, "entries": %s, "nodes": [%s]}`, index, list(states),
		list(entries), strings.Join(nodeList, ",\n"))
}

// storeOf is graph data of the given graph records.
func storeOf(t *testing.T, graphs ...string) *graph.Store {
	t.Helper()
	store, err := graph.Parse([]byte(`{"graphs": [` + strings.Join(graphs, ",\n") + `], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// plug is an output plug to the begin plugs of the given nodes.
func plug(links ...int) string {
	var parts []string
	for _, l := range links {
		parts = append(parts, fmt.Sprintf(`[%d, "m_beginPlug"]`, l))
	}
	return `{"$": "STUStatescriptOutputPlug", "links": [` + strings.Join(parts, ", ") + `]}`
}

// subgraphPlug is an output plug to the begin plugs of the given state nodes that also lists their states as its subgraph's
// (m_subgraphStateIndices), as the game data does, so a node that follows it and later exits it (Instance.Follow, ExitSubgraph) runs
// and stops those states.
func subgraphPlug(states ...int) string {
	var parts, list []string
	for _, s := range states {
		parts = append(parts, fmt.Sprintf(`[%d, "m_beginPlug"]`, s))
		list = append(list, fmt.Sprint(s))
	}
	return `{"$": "STUStatescriptOutputPlug", "links": [` + strings.Join(parts, ", ") + `], "m_subgraphStateIndices": [` +
		strings.Join(list, ", ") + `]}`
}

func floatVar(v float64) string { return fmt.Sprintf(`{"$": "STUConfigVarFloat", "m_value": %v}`, v) }
func boolVar(v int) string      { return fmt.Sprintf(`{"$": "STUConfigVarBool", "m_value": %d}`, v) }
func intVar(v int) string       { return fmt.Sprintf(`{"$": "STUConfigVarInt", "m_value": %d}`, v) }

// dynamicVar is an instance variable; entityVar an entity variable.
func dynamicVar(id int) string {
	return fmt.Sprintf(`{"$": "STUConfigVarDynamic", "m_identifier": %d, "m_global": 0}`, id)
}

func entityVar(id int) string {
	return fmt.Sprintf(`{"$": "STUConfigVarDynamic", "m_identifier": %d, "m_global": 1}`, id)
}

func messageCfg(message uint64) string {
	return fmt.Sprintf(`{"$": "STUConfigVarGameMessage", "m_gameMessage": "0x%016X"}`, message)
}

func varOf(inst *runtime.Instance, id int) expr.Value {
	if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
		return v.Value()
	}
	return nil
}

// componentOf makes the component of an entity over a world and graph data, and the instance of graph 1 with the variables
// given; no frame is run.
func componentOf(t *testing.T, entity uint32, world runtime.World, store *graph.Store, vars []runtime.VarValue) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: entity, World: world, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, vars, true)
	if err != nil {
		t.Fatal(err)
	}
	return c, inst
}

// rigOn is a component of one graph with the given states (node positions) and nodes, whose world the caller gives; frame 0 is run.
func rigOn(t *testing.T, world runtime.World, states []int, nodeList ...string) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	c, inst := componentOf(t, victim, world, storeOf(t, graphJSON(1, states, nil, nodeList...)), nil)
	c.RunFrame(0, nil)
	return c, inst
}

// outPlugTo is an output plug that leads to the in plug of an action node.
func outPlugTo(pos int) string {
	return fmt.Sprintf(`{"$": "STUStatescriptOutputPlug", "links": [[%d, "m_inPlug"]]}`, pos)
}

// setVarThen is a SetVar of a variable to an integer; next is the position it leads to (-1: none).
func setVarThen(pos, variable, value, next int) string {
	fields := `, "m_isAction": 1, "m_out_Var": ` + dynamicVar(variable) + `, "m_value": ` + intVar(value)
	if next >= 0 {
		fields += `, "m_outPlug": ` + outPlugTo(next)
	}
	return node(pos, -1, "STUStatescriptActionSetVar", fields)
}

// varIs reports whether an instance variable holds the integer.
func varIs(inst *runtime.Instance, id, want int) bool {
	v, ok := varOf(inst, id).(int)
	return ok && v == want
}

// stateNode is a state node's JSON: its position is its state number.
func stateNode(state int, class, fields string) string {
	return fmt.Sprintf(`{"pos": %d, "class": %q, "uid": %d, "rid": %d, "remote": -1, "state": %d, "client_only": 0,
		"server_only": 0, "fields": {"m_isState": 1%s}}`, state, class, state, state, state, fields)
}

// graphOf is a component with one instance of a graph of the given nodes (their states numbered by their "state"
// fields, count of them; its logical buttons are state 0), run to the end of frame 0 (15 ms).
func graphOf(t *testing.T, states int, nodeList ...string) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	var list []string
	for i := 0; i < states; i++ {
		list = append(list, fmt.Sprint(i))
	}
	text := `{"graphs": [{"index": 1, "fields": {"m_logicalButtonStateIndices": [0]}, "states": [` + strings.Join(list, ", ") +
		`], "entries": [], "nodes": [` + strings.Join(nodeList, ",\n") + `]}], "bodies": {}, "records": {}}`
	store, err := graph.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	return c, inst
}

// actionNode is an action or condition node's JSON at a position past the states.
func actionNode(pos int, class, fields string) string {
	return fmt.Sprintf(`{"pos": %d, "class": %q, "uid": %d, "rid": %d, "remote": -1, "state": null, "client_only": 0,
		"server_only": 0, "fields": {"m_isState": 0%s}}`, pos, class, pos, pos, fields)
}

// writeVar sets an instance variable.
func writeVar(inst *runtime.Instance, id int, v expr.Value) {
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: id}, true, v)
}

// entryThen is a component of victim's whose graph 1 runs the action at node 1 from its entry at frame 0, with the instance
// variables and the other nodes given; frames 0 and 1 are run.
func entryThen(t *testing.T, w runtime.World, action string, vars []runtime.VarValue, others ...string) *runtime.Instance {
	t.Helper()
	list := append([]string{node(0, -1, "STUStatescriptEntry", `, "m_outPlug": `+outPlugTo(1)), action}, others...)
	store := storeOf(t, graphJSON(1, nil, []int{0}, list...))
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, vars, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	c.RunFrame(1, nil)
	return inst
}
