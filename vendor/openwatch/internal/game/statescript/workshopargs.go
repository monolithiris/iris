// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/settle"
)

// The client's form of a Workshop call's parameters (docs/WORKSHOP.md 3j). Every catalogue graph reads parameter i through
// STUConfigVarGetCGLogicValue over 0x4933[i], which takes only a map (type 13) and resolves it
// : the map's 0x229A names a Workshop value, whose implementation the client finds in the values state of graph
// 0x1B4A (STUStatescriptStateCGLogicValues, m_valueMap: identifier -> expression; 0xCBB n95 runs it on the mode entity), and
// its 0x4932 lists that value's inputs, maps resolved the same way and anything else taken as it is
// (STUConfigVarCGLogicValueInput0..7). A plain value there resolves to nothing, so the client drew no Small Message, HUD text
// or icon (live 2026-11-08). The server evaluates the parameters itself, so each goes to the client as the value Number
// (0x4876), whose implementation is its input 0 as it is, over the server's value.
const (
	workshopArgsVar   = 0x4933
	workshopValueKey  = 0x0D8000000000229A // the map's value identifier
	workshopInputsKey = 0x0D80000000004932 // the map's inputs
	workshopNumber    = 0x0D80000000004876 // Number: STUConfigVarCGLogicValueInput0 in 0x1B4A
	workshopEventVar  = 0x56C5             // the event map (workshop.EventVar): Attacker, Victim... by identifier
)

// VarSendable reports whether a frame sends variable id's value: ValueSendable, and also the Workshop event map, the one
// other map the server sends (its keys are identifiers, mapKey).
func VarSendable(id int, value expr.Value) bool {
	if m, ok := value.(expr.Map); ok && id == workshopEventVar {
		for _, item := range m.Items {
			if k, ok := mapKey(item.Key); !ok || k == 0 || !ValueSendable(item.Value) {
				return false
			}
		}
		return true
	}
	return ValueSendable(value)
}

// ClientValue is a variable's value as the client takes it: a Workshop call's parameters (variable 0x4933) wrapped as the
// client resolves them, and so is a copy of one that the client reads through GetCGLogicValue in the branch the instance takes
// (cgLogicSites); any other variable's value as it is. holds answers a condition node's m_condition on the variable's instance
// (nil: no instance, only the copies read so in every branch are wrapped). g may be nil.
//
// Which branch reads a copy depends on the action's reevaluation (Create Effect 0x1CE8: n10, n17, n31 test the reevaluation
// member #20640): a reevaluated parameter is read through GetCGLogicValue on the client (n11, n16, n32 Stacks, which keep
// evaluating it) and the others as they are (n57, n18, n33). Wrapping every copy broke the plain ones: the parkour's rings
// ("Visible To, Position, and Radius") had their colour wrapped (live 2026-11-09: no rings).
func ClientValue(g *graph.Graph, id int, value expr.Value, holds func(cond any) bool) expr.Value {
	return ClientValueIn(SitesOf(g), id, value, holds)
}

// Sites are the variables of a graph that the client reads through GetCGLogicValue, with where (cgLogicSites).
type Sites map[int][]cgSite

// SitesOf are g's Sites, the same map for a graph for good; nil for no graph. A caller that adds many variables of one graph
// keeps them for ClientValueIn.
func SitesOf(g *graph.Graph) Sites {
	if g == nil {
		return nil
	}
	return cgLogicSites(g)
}

// Conditional reports whether a site of the graph is guarded by a condition, which ClientValueIn evaluates on the instance (holds).
func (s Sites) Conditional() bool {
	for _, sites := range s {
		for _, site := range sites {
			if site.cond != nil {
				return true
			}
		}
	}
	return false
}

// ClientValueIn is ClientValue with the graph's SitesOf.
func ClientValueIn(sites Sites, id int, value expr.Value, holds func(cond any) bool) expr.Value {
	if id != workshopArgsVar {
		if sites != nil && readThroughCGLogic(sites[id], holds) {
			return clientArg(value)
		}
		return value
	}
	args, ok := value.(expr.Array)
	if !ok {
		return value
	}
	out := make(expr.Array, len(args))
	for i, arg := range args {
		out[i] = clientArg(arg)
	}
	return out
}

// readThroughCGLogic reports whether one of the sites reads the variable in the branch the instance takes.
func readThroughCGLogic(sites []cgSite, holds func(cond any) bool) bool {
	for _, site := range sites {
		if site.cond == nil {
			return true
		}
		if holds != nil && holds(site.cond.Field("m_condition")) == site.branch {
			return true
		}
	}
	return false
}

// clientArg is one parameter in the client's form: the value Number over it; nothing stays nothing, and a map is already the
// client's form. Null (the Workshop's null entity, workshop's "Null") goes as nothing: the presenters test a parameter with
// IsValueSpecified (0x1D8A n5 on 29765), so a Number over entity 0 drew "0" and an empty icon for every header and
// subheader left Null (live 2026-11-09, the parkour editor's HUD).
// A text the clients format themselves (expr.ClientText) goes as its value map.
func clientArg(arg expr.Value) expr.Value {
	switch x := arg.(type) {
	case nil, expr.Map:
		return arg
	case *expr.ClientText:
		return x.Value
	case expr.Entity:
		if x.ID == 0 {
			return nil
		}
	}
	return NumberMap(arg)
}

// NumberMap is the Workshop value Number over v: its implementation is its input 0 as it is.
func NumberMap(v expr.Value) expr.Map { return ValueMap(workshopNumber, expr.Array{v}) }

// ValueMap is the Workshop value id over its inputs as the client resolves it: 0x229A names the value, 0x4932
// lists the inputs (at most 8), each a map resolved the same way or a literal taken as it is.
func ValueMap(id uint64, inputs expr.Array) expr.Map {
	return expr.Map{Items: []expr.MapItem{
		{Key: expr.Asset{GUID: workshopValueKey}, Value: expr.Asset{GUID: id}},
		{Key: expr.Asset{GUID: workshopInputsKey}, Value: inputs},
	}}
}

// getCGLogicValue is STUConfigVarGetCGLogicValue (STUConfigVarGetCGLogicValue, the data names it), its m_valueObject the value it resolves.
const getCGLogicValue = "STUConfigVarGetCGLogicValue"

// conditionBool is Condition_Bool (nodes.conditionBool), whose true or false plug guards a site.
const conditionBool = "STUStatescriptCondition_Bool"

// cgSite is a node that reads a variable through GetCGLogicValue: cond is the Condition_Bool whose branch (true: its
// m_truePlug) leads to it, nil when no condition guards it.
type cgSite struct {
	cond   *graph.Node
	branch bool
}

var cgSites, stackSites sync.Map // *graph.Graph -> map[int][]cgSite

// cgLogicSites are, by variable, the client-only nodes of a graph that hand it to GetCGLogicValue as it is (m_valueObject a
// plain dynamic variable), each with the condition that guards it: the condition linked to it, through a chain of up to 6 single
// predecessors (Create Effect's n10 -> n56 -> n11). Looked up once per graph.
func cgLogicSites(g *graph.Graph) map[int][]cgSite {
	if v, ok := cgSites.Load(g); ok {
		return v.(map[int][]cgSite)
	}
	// only a client-only node is the client's own reading: a remote Stack (0x1CE8 n9, n16, n32) runs on the server too,
	// whose frames carry its resolved output, and a node of neither kind (n54, n26-n29) the client never runs. Counting
	// them wrapped the visible-to list n9 had resolved (the client then found the local player in a map and destroyed
	// the effect) and the "None" effect's position n54 reads (its offset became a map): ssscan, live 2026-11-09
	found := sitesWhere(g, func(n *graph.Node) bool { return n.ClientOnly })
	found = settle.Data(found)
	cgSites.Store(g, found)
	return found
}

// PrepareSites looks up the cgLogicSites of every graph of the store now (the server's warm-up), which a graph's first frame
// with a value otherwise does inside a tick: a round's start spent about 10 ms of one tick on them (2026-11-23).
func PrepareSites(store *graph.Store) {
	for _, index := range store.Indexes() {
		if g := store.Graph(index); g != nil {
			cgLogicSites(g)
		}
	}
}

// StackClass is StateStack, the state that keeps evaluating its value (m_value) into m_out_Var while it is on.
const StackClass = "STUStatescriptStateStack"

// Reevaluated reports whether a graph keeps evaluating variable id through GetCGLogicValue in the branch the instance takes
// (holds answers a condition node's m_condition there): a Stack reads it, on either side. Those are a Workshop action's
// reevaluated parameters (Create Effect 0x1CE8: visible-to #20176 n9, position #1629 n11, radius #2101 n16, colour #145 n32,
// each behind its test of the reevaluation #20640); the copies read as they are (n57, n18, n33) are evaluated once.
func Reevaluated(g *graph.Graph, id int, holds func(cond any) bool) bool {
	v, ok := stackSites.Load(g)
	if !ok {
		v, _ = stackSites.LoadOrStore(g, sitesWhere(g, func(n *graph.Node) bool { return n.Class == StackClass }))
	}
	return readThroughCGLogic(v.(map[int][]cgSite)[id], holds)
}

// sitesWhere are, by variable, the nodes keep admits that hand it to GetCGLogicValue as it is (m_valueObject a plain dynamic
// variable), each with the conditions that guard it.
func sitesWhere(g *graph.Graph, keep func(n *graph.Node) bool) map[int][]cgSite {
	type pred struct {
		from *graph.Node
		plug string
	}
	preds := map[int][]pred{}
	for _, n := range g.Nodes {
		if n == nil {
			continue
		}
		for path, plug := range n.Plugs() {
			for _, l := range graph.LinksOf(plug) {
				preds[l.Pos] = append(preds[l.Pos], pred{n, path})
			}
		}
	}
	guards := func(n *graph.Node) []cgSite {
		for depth := 0; depth < 6; depth++ {
			ps := preds[n.Pos]
			var out []cgSite
			for _, p := range ps {
				if p.from.Class == conditionBool {
					out = append(out, cgSite{cond: p.from, branch: p.plug == "m_truePlug"})
				}
			}
			if len(out) > 0 {
				return out
			}
			if len(ps) != 1 {
				break
			}
			n = ps[0].from
		}
		return []cgSite{{}}
	}
	found := map[int][]cgSite{}
	for _, n := range g.Nodes {
		if n == nil || !keep(n) {
			continue
		}
		read := map[int]bool{}
		var walk func(any)
		walk = func(v any) {
			switch x := v.(type) {
			case data.Object:
				if c := x["$"]; c == getCGLogicValue || c == "STUConfigVarGetCGLogicValue" {
					for _, field := range []string{"m_valueObject", "m_valueObject"} { // the store keeps the field by its hash
						if ref, ok := expr.Lvalue(x[field]); ok && ref.Scope == expr.InstanceScope {
							read[ref.ID] = true
						}
					}
				}
				for _, f := range x {
					walk(f)
				}
			case []any:
				for _, f := range x {
					walk(f)
				}
			}
		}
		walk(n.Fields)
		if len(read) == 0 {
			continue
		}
		sites := guards(n)
		for id := range read {
			found[id] = append(found[id], sites...)
		}
	}
	return found
}
