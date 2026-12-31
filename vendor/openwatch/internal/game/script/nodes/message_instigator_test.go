// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a game message sent without an instigator (any SendGameMessage, a world's message) leaving the variable of the
// receiving entry's m_out_Instigator as it was. Stock's entry binding writes the message's instigator (+0x9c) there with
// no condition, and a message whose instigator is invalid carries its sender in it. Real entries: the first three
// graphs with an EntryGameMessage that names an m_out_Instigator variable (68 in the data).
func TestMessageEntryTakesTheSenderAsInstigatorOnRealGraphs(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	const sender = 0x0BAD0042
	checked := 0
	for _, gi := range store.Indexes() {
		if checked >= 3 {
			break
		}
		g := store.Graph(gi)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != "STUStatescriptEntryGameMessage" || n.Field(stuname.M_out_Instigator) == nil {
				continue
			}
			cfg, _ := n.Field("m_gameMessage").(data.Object)
			message := data.GUID(cfg["m_gameMessage"])
			if message == 0 {
				continue
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{},
				Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				continue
			}
			if c.SendMessage(message, &runtime.Params{ByID: map[int]expr.Value{}}, sender) == 0 {
				continue
			}
			c.RunFrame(1, nil)
			if got := expr.ToEntity(inst.Evaluate(n.Field(stuname.M_out_Instigator), nil)); got != sender {
				t.Errorf("graph %X entry n%d message %X: "+stuname.M_out_Instigator+" reads %08X, want the sender %08X", gi, n.Pos, message, got, sender)
			}
			checked++
			break
		}
	}
	if checked < 3 {
		t.Fatalf("%d real graphs checked, want >= 3", checked)
	}
}

// Catches: the entry's m_out_InstigatorMaster variable never written. Stock's entry binding writes
// instance vt+0x1e0(message +0x9c) to field +0xb8; the instance has one implementation of that slot,
// which returns the id it is given, so the variable takes the message's instigator (the sender when it has none) as m_out_Instigator
// does. Real entries: every EntryGameMessage naming an m_out_InstigatorMaster variable (Mercy 01B:10DD n0 among them).
func TestMessageEntryWritesTheInstigatorToM44D0D060OnRealGraphs(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	const sender = 0x0BAD0042
	checked := 0
	for _, gi := range store.Indexes() {
		g := store.Graph(gi)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != "STUStatescriptEntryGameMessage" || n.Field(stuname.M_out_InstigatorMaster) == nil {
				continue
			}
			cfg, _ := n.Field("m_gameMessage").(data.Object)
			message := data.GUID(cfg["m_gameMessage"])
			if message == 0 {
				continue
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{},
				Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				continue
			}
			if c.SendMessage(message, &runtime.Params{ByID: map[int]expr.Value{}}, sender) == 0 {
				continue
			}
			c.RunFrame(1, nil)
			if got := expr.ToEntity(inst.Evaluate(n.Field(stuname.M_out_InstigatorMaster), nil)); got != sender {
				t.Errorf("graph %X entry n%d message %X: "+stuname.M_out_InstigatorMaster+" reads %08X, want the sender %08X", gi, n.Pos, message, got, sender)
			}
			checked++
		}
	}
	if checked < 1 {
		t.Fatalf("%d real graphs checked, want >= 1", checked)
	}
}
