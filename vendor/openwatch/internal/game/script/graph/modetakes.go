// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import "slices"

// TakesMessage reports whether an entry of the graph takes the game message.
func (g *Graph) TakesMessage(message uint64) bool {
	return slices.ContainsFunc(g.Nodes, func(n *Node) bool { return n.takesMessages() && n.MessageID() == message })
}

// ModeTakes reports whether a graph the mode can reach takes the game message: its own, its teams' controllers' and bodies', and
// every graph those name, directly or through others. A controller in hero select asks the mode for a spawn point with 0x685, and
// a mode that has no entry for it in reach never answers (match/modeplay.go).
//
// HYPOTHESIS (the closure rule, phases-and-rooms.md 7.4.3): only graphs that are named so run under a mode, and neither the engine
// nor the map's objects start others. A mode whose answering graph is started that way and named nowhere in reach would
// refute it.
func (s *Store) ModeTakes(mode Mode, message uint64) bool {
	next := []int{mode.Graph}
	for _, team := range mode.Teams {
		next = append(next, team.Controller, team.Body)
	}
	seen := map[int]bool{NoGraph: true}
	for len(next) > 0 {
		index := next[len(next)-1]
		next = next[:len(next)-1]
		if seen[index] {
			continue
		}
		seen[index] = true
		g := s.Graph(index)
		if g == nil {
			continue
		}
		if g.TakesMessage(message) {
			return true
		}
		for ref := range g.GraphRefs() {
			next = append(next, ref)
		}
	}
	return false
}
