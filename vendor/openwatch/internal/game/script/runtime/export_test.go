// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import "openwatch/internal/game/script/graph"

// MayTake is mayTake for the tests outside the package.
func MayTake(g *graph.Graph, message uint64) bool { return mayTake(&Instance{Graph: g}, message) }

// MayTakeByNodes is what mayTake answered when it went through the graph's nodes: the reference its table is held to.
func MayTakeByNodes(g *graph.Graph, message uint64) bool {
	for _, node := range messageNodesOf(g) {
		if named := messageNamed(node).constant; named == message || named == 0 {
			return true
		}
	}
	return false
}

// MessageNodesByScan is the list messageNodesOf keeps, made again from the graph.
func MessageNodesByScan(g *graph.Graph) []*graph.Node {
	var list []*graph.Node
	for _, node := range g.Nodes {
		if !node.ClientOnly && messageNamed(node).has && (node.Class == messageEntryClass || node.IsState()) {
			list = append(list, node)
		}
	}
	return list
}

// MessageNodes is messageNodesOf for the tests outside the package.
func MessageNodes(g *graph.Graph) []*graph.Node { return messageNodesOf(g) }

// NamedMessage is the constant a node's m_gameMessage names.
func NamedMessage(n *graph.Node) uint64 { return messageNamed(n).constant }
