// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	_ "embed"
	"encoding/json"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Operators are the condition graph's operator identifiers: the cases of its Switch (STUStatescriptStateSwitch m_caseSubgraphPlugs; the 7th case has
// no value).
func (c *Catalogue) Operators(store *graph.Store) []uint64 {
	var ops []uint64
	g := store.Graph(c.Condition.Graph)
	if g == nil {
		return nil
	}
	for _, n := range g.Nodes {
		if n.Class != stuname.STUStatescriptStateSwitch {
			continue
		}
		cases, _ := n.Fields[stuname.M_caseSubgraphPlugs].([]any)
		for _, cs := range cases {
			if op := data.GUID(data.Obj(data.Obj(cs)["m_value"])["m_identifier"]); op != 0 {
				ops = append(ops, op)
			}
		}
	}
	return ops
}

// Compile binds a parsed script over the catalogue (operators named by the condition graph's answers, OpsByBehaviour, on a probe
// component) and makes its executor: what a match runs (match.RunWorkshop).
func Compile(cat *Catalogue, store *graph.Store, names *Names, vn *expr.Names, s *Script) (*Executor, *Coverage, error) {
	return compile(cat, store, names, vn, s, withAliases(HeroNames(store)))
}

func compile(cat *Catalogue, store *graph.Store, names *Names, vn *expr.Names, s *Script, heroes map[string]uint64) (*Executor, *Coverage, error) {
	ops, err := compileOperators(cat, store, vn)
	if err != nil {
		return nil, nil, err
	}
	b := &Binder{Cat: cat, Names: names, Ops: ops, Heroes: heroes}
	rules, cov := b.Bind(s)
	x, err := compiledExecutor(cat, store, names, rules, ops)
	if err != nil {
		return nil, cov, err
	}
	x.Settings = s.Workshop
	return x, cov, nil
}

func compileOperators(cat *Catalogue, store *graph.Store, vn *expr.Names) (map[string]uint64, error) {
	probe, err := NewExecutor(cat, store, nil)
	if err != nil {
		return nil, err
	}
	comp := runtime.NewComponent(runtime.Config{Names: vn, Entity: 1, Registry: nodes.New(), Graphs: store, World: &runtime.BaseWorld{}})
	return probe.OpsByBehaviour(comp, cat.Operators(store)), nil
}

func compiledExecutor(cat *Catalogue, store *graph.Store, names *Names, rules []Rule, ops map[string]uint64) (*Executor, error) {
	x, err := NewExecutor(cat, store, rules)
	if err != nil {
		return nil, err
	}
	x.EventNames = names.Events
	x.ActionNames = map[int]string{}
	for n, i := range names.Actions {
		x.ActionNames[i] = n
	}
	x.opSyms = map[uint64]string{}
	for sym, op := range ops {
		x.opSyms[op] = sym
	}
	if i, ok := names.Values[customString]; ok && i < len(cat.Values) {
		x.customString = cat.Values[i].ID
	}
	x.heroNames = heroTexts(store)
	x.memberNames = map[uint64]string{}
	for n, ms := range names.Members {
		for _, m := range ms {
			x.memberNames[m.ID] = n
		}
	}
	x.noneMembers = map[uint64]bool{}
	x.noneShown = map[uint64]uint64{}
	for _, m := range names.Members["None"] {
		x.noneMembers[m.ID] = true
		for _, v := range names.Members["Visible To"] {
			if v.Enum == m.Enum {
				x.noneShown[m.ID] = v.ID
			}
		}
	}
	return x, nil
}

// heroAliases are the older hero names the exports of earlier editors write, to the name the 1.74 data's hero record
// holds (hero_aliases.json: a hand table; MEASURED, the corpus: 12 of 55 scripts write the old name).
//
//go:embed hero_aliases.json
var heroAliases []byte

// withAliases adds each alias whose hero the data names.
func withAliases(heroes map[string]uint64) map[string]uint64 {
	var aliases map[string]string
	if err := json.Unmarshal(heroAliases, &aliases); err != nil {
		panic("workshop: hero_aliases.json: " + err.Error())
	}
	for old, now := range aliases {
		if id := heroes[now]; id != 0 && heroes[old] == 0 {
			heroes[old] = id
		}
	}
	return heroes
}
