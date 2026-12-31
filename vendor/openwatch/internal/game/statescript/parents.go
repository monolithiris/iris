// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

// Parent rules of a full frame, from the stock client's apply of one listed instance:
//
// - it applies the entry's parent first wherever the parent stands in the list (recursion on the pending entry with
// the parent's id), so the list order does not matter;
// - it then looks the parent up by id and searches that parent's
// children for one with the entry's graph: a parent the client does
// not have is an access violation;
// - it writes the child's id into the parent's state.
// returns null only for an index at or past the parent's state count (instance+0xA8) or for an index
// whose graph node is absent; a state that exists but is off is made on demand, so a
// parent state that is not on yet is fine (the body full frame sends every state off, the owner frame turns them on).
//
// A full frame also destroys the network instances it does not list, so a child's parent must be in the same frame.

// ParentRule starts every full-frame parent refusal (tests look for it in the match log).
const ParentRule = "full-frame parent rule"

// checkParents reports the first listed child whose parent the stock client could not resolve: a parent id the frame
// does not list, or a parent state index outside the parent graph's m_states (states: nil when the graph is a hand-built
// one without its states list; then only the id is checked).
func checkParents(ids map[int]bool, parentOf func(id int) *[2]int, states func(id int) (int, bool)) error {
	for id := range ids {
		parent := parentOf(id)
		if parent == nil {
			continue
		}
		if !ids[parent[0]] {
			return errf(ParentRule+": instance %d: parent instance %d is not in the full frame (client reads a null parent)", id, parent[0])
		}
		if n, known := states(parent[0]); known && (parent[1] < 0 || parent[1] >= n) {
			return errf(ParentRule+": instance %d: parent state %d is outside instance %d's %d states (stock writes +0x1C8 through null)", id, parent[1], parent[0], n)
		}
	}
	return nil
}

// checkWireParents is checkParents over a full frame's instance wires.
func checkWireParents(instances []*InstanceWire) error {
	byID := map[int]*InstanceWire{}
	ids := map[int]bool{}
	for _, item := range instances {
		byID[item.ID] = item
		ids[item.ID] = true
	}
	return checkParents(ids, func(id int) *[2]int { return byID[id].Parent }, func(id int) (int, bool) {
		if g := byID[id].Graph; g != nil && len(g.States) > 0 {
			return len(g.States), true
		}
		return 0, false
	})
}

// checkOwnerParents is checkParents over an owner full frame's instances (hand-built graphs: ids only).
func checkOwnerParents(instances []Instance) error {
	byID := map[int]*Instance{}
	ids := map[int]bool{}
	for i := range instances {
		byID[instances[i].Index] = &instances[i]
		ids[instances[i].Index] = true
	}
	return checkParents(ids, func(id int) *[2]int { return byID[id].Parent }, func(int) (int, bool) { return 0, false })
}
