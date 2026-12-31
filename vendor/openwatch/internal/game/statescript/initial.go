// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"fmt"
	"sort"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// The first snapshot of a statescript graph: which states are on and which variables are set once its Entry nodes have
// run.
//
// The client does not run the Entry nodes of an instance the server created ("the server sends what those would have
// done"), so the server has to say which states are on and what the variables hold. This walks the graph from each
// plain Entry the way the engine would:
//
// - an action runs and goes on through its output plug; only SetVar with a constant (or a copy of another variable)
// is understood, any other action is noted;
// - a state turns on, then its sub-graph children and its on-begin plug are followed; a SubScript state (it starts a
// child graph, and a frame must then name the child's instance) is left off;
// - a BooleanSwitch picks a branch. Its condition is a bytecode expression that is not decoded yet, so the branch
// comes from assume (by node position) and else from the default branch; every such guess is written to Notes, so
// the log shows exactly what a frame rests on.
//
// Nodes of classes it does not know (many are only hashes) are noted and not followed. This is a start for the
// heroes' weapon scripts, not a runtime: nothing here reacts to input or time.

const (
	entryClass    = "STUStatescriptEntry"
	setVarClass   = "STUStatescriptActionSetVar"
	switchClass   = "STUStatescriptStateBooleanSwitch"
	subscriptNode = stuname.STUStatescriptStateSubScript // a state that starts a child graph: when on, a frame must also say which instance
	dynamicClass  = "STUConfigVarDynamic"
	scopeEntity   = 1
)

// SubscriptClass is the state class that starts a child graph.
const SubscriptClass = subscriptNode

// Snapshot is what a graph looks like after its Entry nodes ran.
type Snapshot struct {
	Graph           *graph.Graph
	States          map[int]bool // m_states indexes that are on
	Variables       map[int]Value
	EntityVariables map[int]Value
	Notes           []string
}

// OwnerSlots are the owner-frame bits of the states that are on; states without one (client-only or server-only) are
// left out.
func (s *Snapshot) OwnerSlots() []int {
	var states []int
	for state := range s.States {
		states = append(states, state)
	}
	sort.Ints(states)
	var slots []int
	for _, state := range states {
		if slot, ok := s.Graph.OwnerSlot(state); ok {
			slots = append(slots, slot)
		}
	}
	return slots
}

// Presence are the values that have a presence bit in a full frame, by bit.
func (s *Snapshot) Presence() map[int]Value {
	found := map[int]Value{}
	for variable, value := range s.Variables {
		if bit, ok := s.Graph.PresenceBit(variable); ok {
			found[bit] = value
		}
	}
	return found
}

// Constant is a config var that holds a plain value, as a statescript Value; nil for anything else.
func Constant(config any) Value {
	o, ok := config.(data.Object)
	if !ok {
		return nil
	}
	switch o["$"] {
	case "STUConfigVarInt":
		return Int(data.Int(o["m_value"]))
	case "STUConfigVarFloat":
		return Float(data.Float(o["m_value"]))
	case "STUConfigVarBool":
		return Bool(data.Truthy(o["m_value"]))
	}
	return nil
}

type walk struct {
	graph         *graph.Graph
	assume        map[int]bool
	defaultBranch bool
	snapshot      *Snapshot
	entered       map[int]bool // node positions already followed, so a loop ends
}

func (w *walk) note(format string, args ...any) {
	w.snapshot.Notes = append(w.snapshot.Notes, fmt.Sprintf(format, args...))
}

func (w *walk) run(plug any) {
	if !graph.IsPlug(plug) {
		return
	}
	for _, link := range graph.LinksOf(plug.(data.Object)) {
		var node *graph.Node
		if link.Pos >= 0 {
			node = w.graph.Node(link.Pos)
		}
		if node == nil {
			w.note("a link leads to a node that is not in the data (position %d)", link.Pos)
		} else {
			w.enter(node)
		}
	}
}

func (w *walk) enter(node *graph.Node) {
	if w.entered[node.Pos] {
		return
	}
	w.entered[node.Pos] = true
	if node.ClientOnly {
		return // the client runs those itself
	}
	switch {
	case node.Class == setVarClass:
		w.setVariable(node)
		w.run(node.Field("m_outPlug"))
	case node.IsState():
		w.begin(node)
	case node.IsAction():
		w.note("node %d %s: an action that is not run", node.Pos, node.Class)
		w.run(node.Field("m_outPlug"))
	default:
		w.note("node %d %s: not followed (unknown kind of node)", node.Pos, node.Class)
	}
}

func (w *walk) setVariable(node *graph.Node) {
	target, ok := node.Field("m_out_Var").(data.Object)
	if !ok || target["$"] != dynamicClass {
		w.note("node %d: SetVar without a variable", node.Pos)
		return
	}
	variable, scope := data.Int(target["m_identifier"]), data.Int(target[stuname.M_global])
	source := node.Field("m_value")
	value := Constant(source)
	if o, isConfig := source.(data.Object); value == nil && isConfig && o["$"] == dynamicClass {
		value = w.snapshot.Variables[data.Int(o["m_identifier"])]
	}
	if value == nil {
		w.note("node %d: v%d is set to an expression that is not evaluated", node.Pos, variable)
		return
	}
	if scope == scopeEntity {
		w.snapshot.EntityVariables[variable] = value
	} else {
		w.snapshot.Variables[variable] = value
	}
}

func (w *walk) begin(node *graph.Node) {
	if node.Class == subscriptNode {
		w.note("node %d (state %d): starts a child graph, left off", node.Pos, node.State)
		return
	}
	if node.State != graph.NoState {
		w.snapshot.States[node.State] = true
	}
	if node.Class == switchClass {
		branch, assumed := w.assume[node.Pos]
		if !assumed {
			branch = w.defaultBranch
			w.note("node %d (state %d): condition not evaluated, assumed %s", node.Pos, node.State, pyBool(branch))
		}
		if branch {
			w.run(node.Field("m_trueSubgraphPlug"))
		} else {
			w.run(node.Field("m_falseSubgraphPlug"))
		}
	} else {
		w.run(node.Field("m_subgraphPlug"))
	}
	w.run(node.Field("m_onBeginPlug"))
}

func pyBool(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// InitialSnapshot is what g looks like after its Entry nodes ran. assume maps a BooleanSwitch's node position to the
// branch to take; overrides preset variables (a schema's values).
func InitialSnapshot(g *graph.Graph, assume map[int]bool, defaultBranch bool, overrides map[int]Value) *Snapshot {
	w := &walk{
		graph: g, assume: assume, defaultBranch: defaultBranch, entered: map[int]bool{},
		snapshot: &Snapshot{Graph: g, States: map[int]bool{}, Variables: map[int]Value{}, EntityVariables: map[int]Value{}},
	}
	for variable, value := range overrides {
		w.snapshot.Variables[variable] = value
	}
	for _, node := range g.Entries {
		if node != nil && node.Class == entryClass && !node.ClientOnly {
			w.entered[node.Pos] = true
			w.run(node.Field("m_outPlug"))
		}
	}
	return w.snapshot
}
