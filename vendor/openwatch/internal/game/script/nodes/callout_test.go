// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// calloutWorld records the messages a graph sends other entities, with their target and sender.
type calloutWorld struct {
	orderWorld
	targets, senders []uint32
	messages         []uint64
	params           []*runtime.Params
}

func (w *calloutWorld) SendMessage(target uint32, message uint64, params *runtime.Params, sender uint32) {
	w.targets, w.messages, w.params, w.senders = append(w.targets, target), append(w.messages, message), append(w.params, params),
		append(w.senders, sender)
}

// Catches: a callout ("call out a target", STUStatescriptActionCallOutInWorldTarget: the wheel's ACKNOWLEDGE with an entity, 0x5AD n165) telling the entity it
// names nothing, so an objective never ran its 0xC08 entry (0xE8E n163: "<player> wants to attack / defend the objective" and the
// caller's voice criteria). The entity gets message.called_out from the caller, with the instance's instigator, and the plug-less
// action keeps its acknowledgement for the engine; with no entity nothing is sent.
func TestACalloutTellsTheEntityItNames(t *testing.T) {
	t.Parallel()
	const point = 0x80000E8E
	w := &calloutWorld{}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, stuname.STUStatescriptActionCallOutInWorldTarget, `, "m_targetEntity": `+dynamicVar(20)))
	inst.Instigator = victim
	writeVar(inst, 20, expr.Entity{ID: point})
	inst.State(0).Begin(0)
	want := scripttest.Names().CalledOut()
	if want != guidname.MessageCalledOut {
		t.Fatalf("message.called_out is %016X", want)
	}
	if len(w.targets) != 1 || w.targets[0] != point || w.messages[0] != want || w.senders[0] != victim {
		t.Fatalf("sent %X %X from %X, want one %016X to %X from %X", w.targets, w.messages, w.senders, want, point, victim)
	}
	if p := w.params[0]; p == nil || !p.HasInstigator || p.Instigator != victim {
		t.Errorf("the message carries %+v, want the instigator %X", p, victim)
	}
	if len(w.orders) != 1 || len(w.orders[0].Ledger) != 1 || w.orders[0].Ledger[0].Target != point {
		t.Errorf("the engine was given %+v", w.orders)
	}

	empty := &calloutWorld{}
	_, none := rigOn(t, empty, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, stuname.STUStatescriptActionCallOutInWorldTarget, `, "m_targetEntity": `+dynamicVar(20)))
	none.State(0).Begin(0)
	if len(empty.targets) != 0 {
		t.Errorf("a callout of no entity sent %X", empty.targets)
	}
}

// Catches: message.called_out naming a message the objectives do not take. In the install the one STUStatescriptActionCallOutInWorldTarget is the wheel's
// (0x5AD), and the control point (0xE8E), the payload (0x1225) and Capture the Flag (0xCDE) each have an entry for the message.
func TestTheCalledOutMessageIsTheObjectivesEntry(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	want := scripttest.Names().CalledOut()
	callouts := 0
	for _, gi := range store.Indexes() {
		for _, n := range store.Graph(gi).Nodes {
			if n.Class == stuname.STUStatescriptActionCallOutInWorldTarget {
				callouts++
				if gi != 0x5AD {
					t.Errorf("a callout in graph %X", gi)
				}
			}
		}
	}
	if callouts != 1 {
		t.Errorf("%d callout nodes, want the wheel's one", callouts)
	}
	for _, gi := range []int{0xE8E, 0x1225, 0xCDE} {
		found := false
		for _, n := range store.Graph(gi).Nodes {
			if n.Class == "STUStatescriptEntryGameMessage" && data.GUID(data.Obj(n.Fields["m_gameMessage"])["m_gameMessage"]) == want {
				found = true
			}
		}
		if !found {
			t.Errorf("graph %X has no entry for %016X", gi, want)
		}
	}
}
