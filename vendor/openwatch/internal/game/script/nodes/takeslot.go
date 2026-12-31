// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// takeSlot is STUStatescriptStateArrayBorrow: it takes an element out of a list for good. The client's begin (0x1b989e0, by way of
// 0x1b9f390) only clears its mirrored int and two bits, so what the server does is read from the data (phases-and-rooms.md
// 7.5.3): Lucioball's graph 0x1005 fills a queue for each team with 0 to n-1, only this state takes from it, and the spawn manager
// 0x1012 uses what it gets as an index into the team's points. HYPOTHESIS: taken is removed, so the players of a team get
// different points; refuted by a live Lucioball with two of a team on one point, or with a player whose slot changes between
// resets. Whether the end gives the slot back was not read, and it does not here.
type takeSlot struct{ runtime.Base }

func registerTakeSlot(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &takeSlot{runtime.Base{State: s}} }, stuname.STUStatescriptStateArrayBorrow)
}

func (s *takeSlot) OnBegin() {
	list, ok := expr.Lvalue(s.Field(stuname.M_out_Array))
	if !ok {
		return
	}
	index := 0
	if s.Field("m_index") != nil {
		index = expr.Int(s.EvalField("m_index", false))
	}
	array := current(s.Inst, list)
	if index < 0 || index >= len(array) {
		s.Inst.Follow(s.Node, stuname.M_awaitingSubgraphPlug, s.State)
		return
	}
	taken := array[index]
	s.Inst.Write(list, true, slices.Delete(array, index, index+1))
	if target, ok := expr.Lvalue(s.Field(stuname.M_out_BorrowedVal)); ok {
		s.Inst.Write(target, true, taken)
	}
	s.Inst.Follow(s.Node, stuname.M_borrowingSubgraphPlug, s.State)
}

func (s *takeSlot) OnEnd(finished bool) {
	s.Inst.ExitSubgraph(s.Node, stuname.M_borrowingSubgraphPlug)
	s.Inst.ExitSubgraph(s.Node, stuname.M_awaitingSubgraphPlug)
}
