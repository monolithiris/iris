// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// joinSource names the plug whose links led to a join: the node and the path of its plug. The client's key has three
// parts, at +0x1b0, +0x1b8 and +0x1c0 of the instance (the node, the plug's field, the position in the field); a path
// such as "m_transitionPlug[1]" holds the last two. The zero value is a node no plug led to, as an entry.
type joinSource struct {
	node int
	plug string
}

// Join is an arrival at a STUStatescriptAndGate (execute 0x1b6eed0): it follows the join's out plug once m_inputCount
// different sources have arrived. All 21 joins of the install are reached by exactly that many plugs. A source that
// arrives again takes no path, nor does an arrival that is neither the first nor the last. The tally (0x1b73bc0) takes
// the first arrival for the first whatever the count is, so with a count of 0 or 1 a join never fires. Only firing
// forgets the arrivals (0x1b700f0); a state that ends does not.
//
// m_interestedStateIndices lists states of m_states. It can be empty or shorter than the count, because entries,
// conditions and actions lead to joins as well (0x57 position 40, 0x22F position 8, 0x1571 positions 73 and 83). The
// first arrival asks the listed states for a completion check (event 2, 0x1b71220), the last aborts them (event 0,
// operation 2). The true result then counts as the taken transition of the state whose link arrived.
func Join(inst *Instance, node *graph.Node, caller *State) bool {
	source := inst.via
	got := inst.joins[node.Pos]
	if slices.Contains(got, source) {
		return false
	}
	need := data.Int(node.Fields[stuname.M_inputCount])
	if inst.joins == nil {
		inst.joins = map[int][]joinSource{}
	}
	inst.joins[node.Pos] = append(got, source)
	if len(got) == 0 {
		for _, s := range inst.joinStates(node) {
			if s.Active && s != caller {
				s.requestCheck()
			}
		}
		return false
	}
	if len(got) != need-1 {
		return false
	}
	delete(inst.joins, node.Pos)
	if !inst.Follow(node, "m_outPlug", nil) {
		return false
	}
	for _, s := range inst.joinStates(node) {
		if s.Active {
			s.Request(Abort, 0)
		}
	}
	return true
}

// joinStates are the states a join lists (m_interestedStateIndices), in order.
func (i *Instance) joinStates(node *graph.Node) []*State {
	var found []*State
	for _, index := range data.Lst(node.Fields[stuname.M_interestedStateIndices]) {
		if index == nil {
			continue
		}
		if s := i.State(data.Int(index)); s != nil {
			found = append(found, s)
		}
	}
	return found
}
