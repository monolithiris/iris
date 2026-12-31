// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// namedListener is STUStatescriptStateCreateConsoleCommand (the deathmatch family's controller scripts, 0xF73, twice), after
// commit 02f3128c (nodes/named_events.go): a state that waits for an event of the engine under a name (m_name, a 64-bit hash:
// 0x0291AF3A9A13CC9D and 0x00A62F27E7F5179D in the data). When the engine raises it, DeliverNamedEvent writes the event's
// entity to m_out_DebugTarget and a second to m_out_IssuingPlayer and runs m_onCommandPlug. The graph adds the entity to the players' list on the
// first and removes it on the second, so the two are "a player joined" and "a player left" (HYPOTHESIS from that use; the
// names are not in any table). No engine event raises it yet (gap-engine-orders): the state waits, as the plain state did.
type namedListener struct{ runtime.Base }

func (l *namedListener) name() uint64 {
	return data.GUID64(data.Obj(l.Field("m_name"))[stuname.M_hash])
}

// DeliverNamedEvent raises the engine event name on every listener of the component that is on, and reports how many ran.
func DeliverNamedEvent(comp *runtime.Component, name uint64, subject, other expr.Value) int {
	ran := 0
	for _, inst := range comp.Instances() {
		if inst.Stopped {
			continue
		}
		for _, state := range inst.States() {
			l, ok := stateOf[*namedListener](state)
			if !ok || !state.Active || l.name() != name {
				continue
			}
			if target, has := expr.Lvalue(state.Field(stuname.M_out_DebugTarget)); has {
				inst.Write(target, true, subject)
			}
			if target, has := expr.Lvalue(state.Field(stuname.M_out_IssuingPlayer)); has {
				inst.Write(target, true, other)
			}
			inst.Follow(state.Node, stuname.M_onCommandPlug, state)
			ran++
		}
	}
	return ran
}

func registerNamedEvents(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &namedListener{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateCreateConsoleCommand)
}
