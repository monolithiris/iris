// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// sentWorld records the messages a graph gives the world (to another entity, or to every entity).
type sentWorld struct {
	runtime.BaseWorld
	sent []*runtime.Params
}

func (w *sentWorld) SendMessage(target uint32, message uint64, params *runtime.Params, sender uint32) {
	w.sent = append(w.sent, params)
}

// broadcastWorld is a sentWorld that is a Broadcaster (STUStatescriptActionBroadcastClientOnlyGameMessage sends only there). SendGameMessage runs in a plain sentWorld,
// so a broadcast node its out plug reaches (STUStatescriptActionBroadcastGameMessage, which has no instigator field) records nothing.
type broadcastWorld struct{ sentWorld }

func (w *broadcastWorld) Broadcast(message uint64, params *runtime.Params, sender uint32) {
	w.sent = append(w.sent, params)
}

// Catches: a game message given to another entity (SendGameMessage's other targets) or to the world (STUStatescriptActionBroadcastClientOnlyGameMessage) losing
// its instigator, while the copy for the own entity keeps it. Stock builds ONE message with the instigator
// and gives it to every target (self and
// others, every entity of the world). Real nodes of both classes; the instance's instigator is set so the default
// path is visible.
func TestMessageToTheWorldCarriesTheInstigatorOnRealGraphs(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	const instigator = 0x0BAD0077
	checked := map[string]int{}
	for _, gi := range store.Indexes() {
		g := store.Graph(gi)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != stuname.STUStatescriptActionBroadcastClientOnlyGameMessage || checked[n.Class] >= 5 {
				continue
			}
			bw := &broadcastWorld{}
			w := &bw.sentWorld
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: bw,
				Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				continue
			}
			inst.Instigator = instigator
			inst.RunNode(n, nil)
			if len(w.sent) == 0 {
				continue
			}
			want := uint32(instigator)
			if cfg := n.Field(stuname.M_instigatorOverride); cfg != nil {
				want = expr.ToEntity(inst.Evaluate(cfg, nil))
			}
			for _, p := range w.sent {
				if p == nil || !p.HasInstigator || p.Instigator != want {
					t.Errorf("graph %X n%d %s: message to the world carries %+v, want instigator %08X", gi, n.Pos, n.Class, p, want)
				}
			}
			checked[n.Class]++
		}
	}
	if checked[stuname.STUStatescriptActionBroadcastClientOnlyGameMessage] < 3 {
		t.Fatalf("checked %v, want >= 3 "+stuname.STUStatescriptActionBroadcastClientOnlyGameMessage+" nodes that reach the world", checked)
	}

	// SendGameMessage (no real node reaches another entity in a bare world: their targets read state the rig lacks): the
	// target is another entity, whose copy carries the instance's instigator, as the own copy does.
	w := &sentWorld{}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, "STUStatescriptActionSendGameMessage", `, "m_gameMessage": `+messageCfg(0x0C4F)+`, "m_targets": `+dynamicVar(20)))
	writeVar(inst, 20, expr.Entity{ID: bystander}) // a world without a Directory sends to one entity
	inst.Instigator = attacker
	inst.State(0).Begin(0)
	if len(w.sent) != 1 || w.sent[0] == nil || !w.sent[0].HasInstigator || w.sent[0].Instigator != attacker {
		t.Errorf("SendGameMessage gave the other entity %+v, want one message with instigator %08X", w.sent, attacker)
	}
}

// heardWorld is a Broadcaster that records the messages given to every entity.
type heardWorld struct {
	runtime.BaseWorld
	heard []uint64
}

func (w *heardWorld) Broadcast(message uint64, params *runtime.Params, sender uint32) {
	w.heard = append(w.heard, message)
}

// Catches: a STUStatescriptActionBroadcastGameMessage whose m_gameMessage is a variable sending nothing: only a literal
// message was read. Storm Rising's mission record (0x0308000000000001) overrides 0x198D's #20255 with 0xDB9 for n10, the
// one sender of the message that map 0xAFE's graphs 0x1A51, 0x1A52 and 0x1CF4 wait for.
func TestABroadcastSendsTheMessageItsVariableHolds(t *testing.T) {
	t.Parallel()
	w := &heardWorld{}
	entryThen(t, w, actionNode(1, "STUStatescriptActionBroadcastGameMessage", `, "m_gameMessage": `+dynamicVar(20255)),
		[]runtime.VarValue{{Scope: expr.InstanceScope, ID: 20255, Value: expr.Asset{GUID: 0x0DB9}}})
	if len(w.heard) != 1 || w.heard[0] != 0x0DB9 {
		t.Fatalf("broadcast %X, want message 0xDB9", w.heard)
	}
}
