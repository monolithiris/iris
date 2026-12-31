// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"errors"
	"slices"
	"strings"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// A jump of a running instance to one of its states, for test runs (a lesson deep in a step graph: the Tutorial's ability step
// 0xB58 reaches its Visor phase only after five lessons of input and voice lines). It is the chain the graph walks itself, cut
// short: the states that lead to the target by their own plugs (a gate's onTrue, a line's onFinished, a begin's link; not a
// container's subgraph, which holds the target and stays) are its predecessors. Of them, the active ones end quietly (no plug of
// theirs is followed, as the instance's teardown ends states), and the actions their plugs run on the way (a SetVar, a
// SendGameMessage: 0xB58 n73's onBegin sends 0x575, the Visor charge let go, n23) run once each, in the chain's order, so what
// the skipped lessons hand on is handed on; a state they would begin is not begun (the chain holds it). Then the target begins as a link
// into its begin plug would begin it.

// ErrNotAState: the jump's target is no state of the instance's graph.
var ErrNotAState = errors.New("runtime: the jump's target is no state of the graph")

// subgraphClass is the class of a container's subgraph plug (STUStatescriptOutputPlugSubgraph).
const subgraphClass = stuname.STUStatescriptOutputPlugSubgraph

// Jump is what JumpTo did: the predecessor states it ended and the actions it ran, by node position.
type Jump struct {
	Ended []int `json:"ended"`
	Ran   []int `json:"ran"`
}

// makers are the action classes that make an entity (the map's AI spawner bot through the criterion event STUStatescriptActionStrobeAISpawners, a
// CreateEntity, a dummy bot): a jump does not run them for the lessons it skips, which the player would have played to their
// end (the bots of 0xB57's shooting lesson destroyed); what a lesson hands on (its messages and variables) it does run.
var makers = map[string]bool{stuname.STUStatescriptActionStrobeAISpawners: true, "STUStatescriptActionCreateEntity": true, stuname.STUStatescriptActionRequestDummy: true}

// JumpTo ends the predecessors of the state at position target and begins it (above).
func (i *Instance) JumpTo(target int) (Jump, error) {
	node := i.Graph.Node(target)
	if node == nil || !node.IsState() {
		return Jump{}, ErrNotAState
	}
	j := i.skipTo(i.predecessors(node))
	if s := i.NodeState(node); s != nil && !s.Active {
		s.Begin(0)
	}
	return j, nil
}

// ErrNoWriter: no SetVar of the graph writes that value to the variable.
var ErrNoWriter = errors.New("runtime: no SetVar of the graph writes that value")

// PassTo plays the graph on to its write of value to the variable id (a SetVar whose m_value is that constant: 0xB55 n36 writes
// TutorialCurrentPhase 2, the end of the Tutorial's first step), as JumpTo reaches a state: the states that lead to the write end
// quietly and the actions on their plugs run, the write itself with them, so a step graph hands on what its lessons send
// (0xB57's 0x579, the weapon let go, and the other locks of the body's 0xB40) and the next step begins as after a played step.
// The state the write follows (0xB55 n97, a wait) is not begun: it is passed. The value is read as SetVar reads it (by
// reference, vt+0x28).
func (i *Instance) PassTo(id int, value expr.Value) (Jump, error) {
	for _, n := range i.Graph.Nodes {
		if n.Class != "STUStatescriptActionSetVar" {
			continue
		}
		target, ok := expr.Lvalue(n.Fields["m_out_Var"])
		if !ok || target.ID != id || !expr.Equal(i.EvalFieldOf(n.Class, n.Fields, "m_value", nil, true), value) {
			continue
		}
		chain := i.predecessors(n)
		if len(chain) == 0 {
			continue
		}
		return i.skipTo(i.withBranches(chain, n)), nil
	}
	return Jump{}, ErrNoWriter
}

// skipTo ends the active states of the chain quietly and runs the actions on their plugs (JumpTo).
func (i *Instance) skipTo(chain []int) Jump {
	var j Jump
	was := i.Teardown
	i.Teardown = true // End follows no plug and leaves the subgraph to the loop below
	for _, pos := range chain {
		if s := i.NodeState(i.Graph.Node(pos)); s != nil && s.Active {
			s.End(false)
			j.Ended = append(j.Ended, pos)
		}
	}
	i.Teardown = was
	for _, pos := range chain {
		if s := i.NodeState(i.Graph.Node(pos)); s != nil {
			i.dropBegins([]*State{s})
		}
		plugs := i.Graph.Node(pos).Plugs()
		for _, path := range firingOrder(plugs) {
			plug := plugs[path]
			if data.Str(plug["$"]) == subgraphClass || path == "m_onAbortPlug" {
				continue
			}
			for _, link := range graph.LinksOf(plug) {
				action := i.Graph.Node(link.Pos)
				if action == nil || !action.IsAction() || !accepts(action) || slices.Contains(j.Ran, action.Pos) {
					continue
				}
				i.replaying = true // what the action would begin is in the chain, or after the target
				i.RunNode(action, nil)
				i.replaying = false
				j.Ran = append(j.Ran, action.Pos)
			}
		}
	}
	return j
}

// predecessors are the states that lead to node by their own plugs (not by a subgraph plug), in the order the chain walks them
// (the farthest first).
func (i *Instance) predecessors(node *graph.Node) []int {
	into := map[int][]int{} // target position -> the states whose non-subgraph plugs link to it (through actions too)
	for _, n := range i.Graph.Nodes {
		plugs := n.Plugs()
		for _, path := range firingOrder(plugs) {
			plug := plugs[path]
			if data.Str(plug["$"]) == subgraphClass {
				continue
			}
			for _, link := range graph.LinksOf(plug) {
				if link.Pos >= 0 && link.Pos != n.Pos {
					into[link.Pos] = append(into[link.Pos], n.Pos)
				}
			}
		}
	}
	seen := map[int]bool{node.Pos: true}
	var order []int
	todo := []int{node.Pos}
	for len(todo) > 0 {
		pos := todo[0]
		todo = todo[1:]
		for _, from := range into[pos] {
			if seen[from] {
				continue
			}
			seen[from] = true
			todo = append(todo, from)
			if n := i.Graph.Node(from); n != nil && n.IsState() {
				order = append(order, from)
			}
		}
	}
	slices.Reverse(order)
	return i.withInner(order, node)
}

// withBranches is what a pass plays (PassTo): beside the chain, everything the step is running leads to, as a step played to
// its end has played it: the states the graph's active states lead to by their plugs and subgraphs (a begun switch's running
// side only), with the side branches of the chain (0xB57 n4's onBegin wait n43, whose end sends 0x57A, 0x59C and n60's
// 0x579) and the parallel lessons of another root (0xB55's root n0 begins n1, whose line n47 sends 0x606, the reticle back,
// while n13's lessons lead to the write). Left out: what the target leads to, and the states that hold the way to it (a root,
// which the next value ends).
func (i *Instance) withBranches(chain []int, target *graph.Node) []int {
	after := map[int]bool{target.Pos: true}
	for todo := []int{target.Pos}; len(todo) > 0; todo = todo[1:] {
		for _, next := range i.next(i.Graph.Node(todo[0])) {
			if !after[next] {
				after[next] = true
				todo = append(todo, next)
			}
		}
	}
	held := i.NodeState(i.Graph.Node(chain[len(chain)-1]))
	holds := func(n *graph.Node) bool {
		s := i.NodeState(n)
		return s != nil && s != held && i.within(n, held)
	}
	seen := map[int]bool{}
	var todo []int
	for _, n := range i.Graph.Nodes {
		if s := i.NodeState(n); n.IsState() && s != nil && s.Active {
			todo = append(todo, n.Pos)
		}
	}
	todo = append(todo, chain...)
	var out []int
	for ; len(todo) > 0; todo = todo[1:] {
		pos := todo[0]
		if seen[pos] || after[pos] {
			continue
		}
		seen[pos] = true
		n := i.Graph.Node(pos)
		if n.IsState() && !holds(n) {
			out = append(out, pos)
		}
		todo = append(todo, i.next(n)...)
		s := i.NodeState(n)
		plugs := n.Plugs()
		for _, path := range firingOrder(plugs) {
			plug := plugs[path]
			if data.Str(plug["$"]) != subgraphClass {
				continue
			}
			if s != nil && s.Active && !i.plugRuns(plug) {
				continue // the side of a begun switch that does not run
			}
			for _, index := range data.Lst(plug[subgraphStates]) {
				if index != nil {
					if listed := i.Graph.State(data.Int(index)); listed != nil {
						todo = append(todo, listed.Pos)
					}
				}
			}
		}
	}
	return out
}

// plugRuns reports whether a state the subgraph plug lists, or a state of their subgraphs, is active.
func (i *Instance) plugRuns(plug data.Object) bool {
	for _, n := range i.Graph.Nodes {
		if s := i.NodeState(n); n.IsState() && s != nil && s.Active && i.inPlug(plug, s) {
			return true
		}
	}
	return false
}

// inPlug reports whether s is a state a subgraph plug lists, or a state of their subgraphs.
func (i *Instance) inPlug(plug data.Object, s *State) bool {
	for _, index := range data.Lst(plug[subgraphStates]) {
		if index == nil {
			continue
		}
		if listed := i.Graph.State(data.Int(index)); listed != nil && i.within(listed, s) {
			return true
		}
	}
	return false
}

// next are the nodes a node's own plugs (not its subgraph plugs) link to.
func (i *Instance) next(n *graph.Node) []int {
	if n == nil {
		return nil
	}
	var out []int
	for path, plug := range n.Plugs() {
		if data.Str(plug["$"]) == subgraphClass || path == "m_onAbortPlug" {
			continue
		}
		for _, link := range graph.LinksOf(plug) {
			if i.Graph.Node(link.Pos) != nil {
				out = append(out, link.Pos)
			}
		}
	}
	slices.Sort(out)
	return out
}

// withInner puts before each state of the chain the states of its subgraphs (a lesson container's lessons: 0xB57's weapon
// lesson sends 0x579 from inside one), which a passed container has played; a state whose subgraphs hold the target (or the
// state nearest it, for an action's target) is not passed and is left out with its subgraphs.
func (i *Instance) withInner(chain []int, target *graph.Node) []int {
	if len(chain) == 0 {
		return chain
	}
	held := []*State{i.NodeState(target), i.NodeState(i.Graph.Node(chain[len(chain)-1]))}
	holds := func(n *graph.Node) bool {
		for _, s := range held {
			if s != nil && s.Node != n && i.within(n, s) {
				return true
			}
		}
		return false
	}
	seen := map[int]bool{}
	for _, pos := range chain {
		seen[pos] = true // a state of the chain goes in at its own place
	}
	added := map[int]bool{}
	var out []int
	for _, pos := range chain {
		n := i.Graph.Node(pos)
		if holds(n) || added[pos] {
			continue
		}
		for _, inner := range i.Graph.Nodes { // the graph's states, not only the ones made yet (States)
			if inner == n || !inner.IsState() || seen[inner.Pos] {
				continue
			}
			if s := i.NodeState(inner); s != nil && i.within(n, s) && !holds(inner) {
				seen[inner.Pos], added[inner.Pos] = true, true
				out = append(out, inner.Pos)
			}
		}
		added[pos] = true
		out = append(out, pos)
	}
	return out
}

// firingOrder are a state's plug paths in the order a state that ran its course fires them: its begin first, its finish and
// end last, the others (by name) between. A replay that fired the end before the begin sent a lesson's "objective done" (0x5BC)
// ahead of its "new objective" (0x5BB), so the Tutorial's objective stood checked after a jump.
func firingOrder(plugs map[string]data.Object) []string {
	rank := func(path string) int {
		switch path {
		case "m_onBeginPlug":
			return 0
		case "m_onFinishedPlug":
			return 2
		case "m_onEndPlug":
			return 3
		}
		return 1
	}
	paths := make([]string, 0, len(plugs))
	for path := range plugs {
		paths = append(paths, path)
	}
	slices.SortFunc(paths, func(a, b string) int {
		if d := rank(a) - rank(b); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	return paths
}
