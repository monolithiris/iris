// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import "openwatch/internal/game/script/runtime"

// The stage state STUStatescriptStateProxyDone: its begin and end
// take the instance's component (state +0x78 vt+0x30) and, for each holder on its list (+0x328, count +0x330: the per-target
// family's states that made a child on it, added by from the makers / /), call the
// holder's interface at vt+0x18 = with true at the begin
// and false at the end. marks the matching entry's child (+0x25) and, once every entry is marked (and only once:
// +0x1F4), posts the state's event 1, which follows m_allDonePlug. The one use, the pet power graph
// 0x2FBE n117 (Bounty Hunter, Deathmatch), sits in n106's per-target plug, whose m_allDonePlug aborts n106: once the pet's child
// has set its power, the per-target state ends.
type modeStage struct{ runtime.Base }

func registerModeStage(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &modeStage{Base: runtime.Base{State: s}} }, "STUStatescriptStateProxyDone")
}

func (m *modeStage) OnBegin()            { m.report(true) }
func (m *modeStage) OnEnd(finished bool) { m.report(false) }

// stageHolder is a state that made children and counts which of them are at their stage.
type stageHolder interface {
	childStaged(child *runtime.Instance, at bool)
}

// report tells the states that hold the instance (the maker's states one level up, Instance.Above) that it is at its stage.
func (m *modeStage) report(at bool) {
	above := m.Inst.Above
	if above == nil {
		return
	}
	for _, s := range above.States() {
		if h, ok := s.H.(stageHolder); ok {
			h.childStaged(m.Inst, at)
		}
	}
}
