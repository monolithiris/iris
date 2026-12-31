// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// proxyExitClass is the proxy's exit: a state inside a for-each's per-element
// plug that runs its m_exitSubgraphPlug back in the instance that holds the element. CODE: its begin compares
// m_proxyUniqueID (+0xF0) with its instance's number (+8): in the instance the proxy's plug numbers (the element's), it takes the
// holders on its component's list (+0x328, count +0x330: the for-each family's states that made the element, modestage.go) and
// queues each one's instance an event of kind 0 at its own node; in any other instance it
// follows m_exitSubgraphPlug. Its end does the same with an event of kind 2, else ends
// the exit sub-graph. The one use in the data, 0x2535 n91 (proxy 107, the units' common graph), sits under the
// for-each 0x2535 n74 (its m_doByProxyPlug numbered 107) and broadcasts 0x114D from its exit (n90).
// INFERRED: that the holder's events 0 and 2 at the node begin and end the node's state there (their handling, 's
// consumer, is not read); they are run at once here, not queued.
const proxyExitClass = "STUStatescriptStateProxyExit"

type proxyExit struct{ runtime.Base }

func registerProxyExit(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &proxyExit{Base: runtime.Base{State: s}} }, proxyExitClass)
}

func (p *proxyExit) OnEnter() {
	switch target := p.target(); target {
	case nil:
	case p.State:
		p.Inst.Follow(p.Node, "m_exitSubgraphPlug", p.State)
	default:
		target.Begin(0)
	}
}

func (p *proxyExit) Reentry() { p.OnEnter() }

func (p *proxyExit) OnEnd(bool) {
	switch target := p.target(); target {
	case nil:
	case p.State:
		p.Inst.ExitSubgraph(p.Node, "m_exitSubgraphPlug")
	default:
		target.End(false)
	}
}

// target is the node's state in the instance that holds this one's element, when this instance is the element the proxy
// numbers: a section child (runtime.Component.CreateSection) by its number, a for-each scope (runtime.Component.CreateScope,
// whose number the client's shared family begin also gives from the plug) by its for-each's m_doByProxyPlug.
// A numbered section with no holder has nowhere to relay. Other instances run the exit locally.
func (p *proxyExit) target() *runtime.State {
	number := data.Int(p.Field(stuname.M_proxyUniqueID))
	if number == 0 {
		return p.State
	}
	inst := p.Inst
	switch {
	case inst.Section == number:
		if inst.Above != nil {
			return inst.Above.NodeState(p.Node)
		}
		return nil
	case inst.Scope && inst.Parent != nil:
		if maker := inst.Parent.State(inst.ParentState); maker != nil &&
			runtime.SectionOfPlug(maker.Node.Field(stuname.M_doByProxyPlug)) == number {
			return inst.Parent.NodeState(p.Node)
		}
	}
	return p.State
}
