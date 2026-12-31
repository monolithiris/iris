// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import (
	"openwatch/internal/casc"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
)

// The client-only rule (sc6): a state the server can never begin is not a server miss. A node is client-only when the
// data flags it (client_only), or when every plug path from a graph entry to it passes a client-only node (its subtree:
// the server never runs the client-only node, so never follows its plugs). A graph is server-run when some launcher is:
// a non-graph asset that names it (hero/entity definition, 053/075), a graph-level ref of a server-run graph, or a node
// of a server-run graph that is not client-only. A graph whose launchers are all client-only nodes (18C1 under 18C0's
// client-only nodes) or client-only graphs is client-only as a whole, and all its states are CLIENT-ONLY.

// launch is one asset that names a graph: parent is the naming graph's index (-1 for a non-graph asset), nodes the
// parent's node positions whose fields name it (empty: the ref is graph-level or the parent graph is not in the store).
type launch struct {
	parent int
	nodes  []int
}

// serverRun is the least fixpoint of "launched by a server launcher" over the graphs that have launches; a graph with no
// launch (a walk root) is server-run.
func serverRun(launches map[int][]launch, clientNodes map[int]map[int]bool) map[int]bool {
	run := map[int]bool{}
	for changed := true; changed; {
		changed = false
		for child, ls := range launches {
			if run[child] {
				continue
			}
			for _, l := range ls {
				if l.parent < 0 {
					run[child] = true
				} else if run[l.parent] && len(l.nodes) == 0 {
					run[child] = true
				} else if run[l.parent] {
					for _, n := range l.nodes {
						if !clientNodes[l.parent][n] {
							run[child] = true
							break
						}
					}
				}
				if run[child] {
					changed = true
					break
				}
			}
		}
	}
	return run
}

// clientOnlyNodes lists the graph's nodes the server never runs: flagged client-only, or reached from the entries only
// through a flagged node.
func clientOnlyNodes(g *graph.Graph) map[int]bool {
	edges := map[int][]int{}
	for _, node := range g.Nodes {
		var targets []int
		collect(node.Fields, &targets)
		edges[node.Pos] = targets
	}
	flagged := map[int]bool{}
	for _, node := range g.Nodes {
		if node.ClientOnly {
			flagged[node.Pos] = true
		}
	}
	bfs := func(through func(int) bool) map[int]bool {
		seen := map[int]bool{}
		var queue []int
		for _, e := range g.Entries {
			if e != nil && !seen[e.Pos] && through(e.Pos) {
				seen[e.Pos] = true
				queue = append(queue, e.Pos)
			}
		}
		for len(queue) > 0 {
			p := queue[0]
			queue = queue[1:]
			for _, t := range edges[p] {
				if !seen[t] && through(t) {
					seen[t] = true
					queue = append(queue, t)
				}
			}
		}
		return seen
	}
	all := bfs(func(int) bool { return true })
	server := bfs(func(p int) bool { return !flagged[p] })
	out := map[int]bool{}
	for p := range flagged {
		out[p] = true
	}
	for p := range all {
		if !server[p] {
			out[p] = true
		}
	}
	return out
}

// nodesNaming lists the positions of g's nodes whose fields name the 01B graph child (by index).
func nodesNaming(g *graph.Graph, child int) []int {
	var out []int
	for _, node := range g.Nodes {
		if names(node.Fields, child) {
			out = append(out, node.Pos)
		}
	}
	return out
}

func names(v any, child int) bool {
	switch x := v.(type) {
	case string:
		if data.IsGUIDText(x) {
			id := data.GUID(x)
			return casc.AssetType(id) == 0x01B && int(id&0xFFFFFFFF) == child
		}
	case data.Object:
		for _, c := range x {
			if names(c, child) {
				return true
			}
		}
	case []any:
		for _, c := range x {
			if names(c, child) {
				return true
			}
		}
	}
	return false
}
