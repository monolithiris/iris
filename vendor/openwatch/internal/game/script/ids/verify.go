// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package ids

import (
	"fmt"
	"strconv"
	"strings"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// Level is how serious a finding is.
type Level int

// The levels of a finding.
const (
	// OK: the entry holds in the install's graphs.
	OK Level = iota
	// Unused: the entry may hold, but no graph names it (a message or variable only the engine and the client use, an asset
	// only the client's tables hold): its evidence is what it rests on.
	Unused
	// Broken: the table and the graphs disagree; the entry must be fixed for this version.
	Broken
)

func (l Level) String() string {
	return [...]string{"ok", "unused", "BROKEN"}[l]
}

// Finding is the result of checking one entry.
type Finding struct {
	Name    string
	Level   Level
	Kind    string
	Value   string
	Message string
}

// Node is what a walk over the install's graphs shows of one node: its graph, position, class, m_states index, its fields
// in the generic form of the graph data, and the variables the graph lists for it (Pos -1 is the graph itself: its own fields
// and its sync variables).
type Node struct {
	Graph int
	Pos   int
	Class string
	// State is the node's m_states index, -1 for a node that is no state.
	State int
	// Fields are the node's fields (the graph's, for Pos -1).
	Fields map[string]any
	// Vars are variable ids the graph names outside the fields (its sync variables).
	Vars []int
}

// Install is what the install's graphs hold that the table's entries are checked against.
type Install struct {
	graphs map[int]*graphFacts
	// guids counts the nodes that name each asset GUID (a message heard or sent, a tag, an identifier, ...).
	guids map[uint64]int
	// identifiers are the 16-bit ids every graph names: dynamic variables and parameters (m_identifier), schema and
	// parameter entries (the low bits of their 01C and 026 GUIDs).
	identifiers map[int]int
}

type graphFacts struct {
	nodes       map[int]Node
	states      map[int]Node
	classes     map[string]bool
	identifiers map[int]bool
}

// Collect gathers what the table is checked against from a walk over the install's graphs: walk calls visit for each node
// of each graph and once for each graph with Pos -1.
func Collect(walk func(visit func(Node))) *Install {
	in := &Install{graphs: map[int]*graphFacts{}, guids: map[uint64]int{}, identifiers: map[int]int{}}
	walk(func(n Node) {
		g := in.graphs[n.Graph]
		if g == nil {
			g = &graphFacts{nodes: map[int]Node{}, states: map[int]Node{}, classes: map[string]bool{}, identifiers: map[int]bool{}}
			in.graphs[n.Graph] = g
		}
		if n.Pos >= 0 {
			g.nodes[n.Pos] = Node{Graph: n.Graph, Pos: n.Pos, Class: n.Class, State: n.State}
			if n.State >= 0 {
				g.states[n.State] = g.nodes[n.Pos]
			}
			g.classes[n.Class] = true
		}
		note := func(id int) {
			if id != 0 {
				g.identifiers[id] = true
				in.identifiers[id]++
			}
		}
		for _, id := range n.Vars {
			note(id)
		}
		seen := map[uint64]bool{}
		var walkValue func(v any)
		walkValue = func(v any) {
			switch x := v.(type) {
			case map[string]any:
				if id, ok := x["m_identifier"]; ok && data.IsInt(id) {
					note(data.Int(id))
				}
				for _, field := range []string{stuname.M_decl, stuname.M_def} {
					if guid := data.GUID(x[field]); guid != 0 {
						note(int(guid & 0xFFFF))
					}
				}
				for key, value := range x {
					if key != "links" {
						walkValue(value)
					}
				}
			case []any:
				for _, item := range x {
					walkValue(item)
				}
			case string:
				if data.IsGUIDText(x) {
					seen[data.GUID(x)] = true
				}
			}
		}
		walkValue(n.Fields)
		for guid := range seen {
			in.guids[guid]++
		}
	})
	return in
}

// Verify checks every entry against the install's graphs and returns one finding per entry, in name order:
// - a graph must be in the install and, when the entry names a class, have a node of that class;
// - a node must be a node of its graph at that position, a state a state of its graph at that m_states index, of the
// entry's class when it names one;
// - a variable must be named by its graph (any graph, for one with no graph); one no graph names is unused;
// - a message, a parameter or an asset must be named by some graph; one no graph names is unused.
func (t *Table) Verify(in *Install) []Finding {
	var out []Finding
	for _, name := range t.Names() {
		e := t.IDs[name]
		f := Finding{Name: name, Level: OK, Kind: e.Kind, Value: e.Value}
		f.Level, f.Message = t.verifyEntry(in, e)
		out = append(out, f)
	}
	return out
}

func (t *Table) verifyEntry(in *Install, e Entry) (Level, string) {
	graphOf := func() (*graphFacts, string) {
		index := t.IDs[e.Graph].value
		g := in.graphs[int(index)]
		if g == nil {
			return nil, fmt.Sprintf("its graph %s (%04X) is not in the install", e.Graph, index)
		}
		return g, ""
	}
	switch e.Kind {
	case KindGraph:
		g := in.graphs[int(e.value)]
		if g == nil {
			return Broken, fmt.Sprintf("graph %04X is not in the install", e.value)
		}
		if e.Class != "" && !g.classes[e.Class] {
			return Broken, fmt.Sprintf("graph %04X has no node of class %s", e.value, e.Class)
		}
		return OK, fmt.Sprintf("%d nodes", len(g.nodes))
	case KindNode, KindState:
		g, missing := graphOf()
		if g == nil {
			return Broken, missing
		}
		what, nodes := "node", g.nodes
		if e.Kind == KindState {
			what, nodes = "state", g.states
		}
		n, ok := nodes[int(e.value)]
		switch {
		case !ok:
			return Broken, fmt.Sprintf("graph %04X has no %s %d", t.IDs[e.Graph].value, what, e.value)
		case e.Class != "" && n.Class != e.Class:
			return Broken, fmt.Sprintf("%s %d is %s, the table says %s", what, e.value, n.Class, e.Class)
		}
		return OK, fmt.Sprintf("n%d st%d %s", n.Pos, n.State, n.Class)
	case KindVar:
		if e.Graph != "" {
			g, missing := graphOf()
			if g == nil {
				return Broken, missing
			}
			if !g.identifiers[int(e.value)] {
				return Broken, fmt.Sprintf("graph %04X neither reads nor writes variable %d", t.IDs[e.Graph].value, e.value)
			}
			return OK, fmt.Sprintf("named in graph %04X", t.IDs[e.Graph].value)
		}
		if n := in.identifiers[int(e.value)]; n > 0 {
			return OK, fmt.Sprintf("named %d times", n)
		}
		return Unused, "no graph names the variable"
	case KindParam:
		if n := in.identifiers[int(e.value)]; n > 0 {
			return OK, fmt.Sprintf("named %d times", n)
		}
		return Unused, "no graph names the parameter"
	default:
		if n := in.guids[e.value]; n > 0 {
			return OK, fmt.Sprintf("named by %d nodes", n)
		}
		return Unused, "no graph names it"
	}
}

// Summary counts findings by level, as prints it.
func Summary(findings []Finding) string {
	counts := map[Level]int{}
	for _, f := range findings {
		counts[f.Level]++
	}
	var parts []string
	for _, l := range []Level{OK, Unused, Broken} {
		parts = append(parts, strconv.Itoa(counts[l])+" "+strings.ToLower(l.String()))
	}
	return fmt.Sprintf("%d ids: %s", len(findings), strings.Join(parts, ", "))
}
