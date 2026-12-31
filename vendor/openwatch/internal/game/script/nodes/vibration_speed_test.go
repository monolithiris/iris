// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// TestAshesShotVibrationStaysOnForItsRecord: Ashe's weapon graph 0x14FC n187 (state 101) is a GamePadVibration whose speed
// (m_timeScalar) is an STUConfigVarFloat with no m_value in the asset. The client's loader gives it 1.0 through the vibration
// class's path default, so its begin keeps
// the state on for the record's length. Fails while the absent m_value maps to 0 (the server aborts it at begin: s72's
// !i9n187 rollbacks on every shot).
func TestAshesShotVibrationStaysOnForItsRecord(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	g := store.Graph(0x14FC)
	if g == nil {
		t.Fatal("no graph 0x14FC")
	}
	if len(g.Nodes) <= 187 || g.Nodes[187].Class != "STUStatescriptStateGamePadVibration" {
		t.Fatal("0x14FC n187 is not a vibration")
	}
	n := g.Nodes[187]
	seconds, ok := store.Vibration(n.Field("m_vibration"))
	if !ok || seconds <= 0 {
		t.Fatalf("n187 record length %v %v", seconds, ok)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	st := inst.State(n.State)
	st.Begin(0)
	c.RunFrame(1, nil)
	if !st.Active {
		t.Fatalf("n187 aborted at begin; the client holds it on for %v s", seconds)
	}
	// on through the record's length (speed 1: length = seconds), off after it
	last := int(seconds*1000)/c.FrameMS - 1
	for f := 2; f <= last; f++ {
		c.RunFrame(f, nil)
	}
	if !st.Active {
		t.Fatalf("n187 ended before its record's %v s", seconds)
	}
	for f := last + 1; f <= last+4; f++ {
		c.RunFrame(f, nil)
	}
	if st.Active {
		t.Errorf("n187 still on after its record's %v s", seconds)
	}
}

// TestPlay6sWeaponVibrationsStayOnForTheirRecords: the play6 vibration rollbacks of other heroes (s107) are the same
// absent speed as Ashe's n187: Baptiste's weapon 0x1932 states 69/70 (!i9n122, !i9n123: 75 rows), Genji's 0x304 states
// 46/47 (!i10n90, !i10n91: 51 rows) and Brigitte's 0xEE3 state 65 (n98 holder rows) predicted on by the client and off
// on the server (a1992faf, before the path defaults). Every vibration state of these graphs whose record has a length
// stays on after its begin, as the client's begin keeps it with the path-default speed 1.
func TestPlay6sWeaponVibrationsStayOnForTheirRecords(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	for _, tc := range []struct {
		graph  int
		states []int
	}{{0x1932, []int{69, 70}}, {0x304, []int{46, 47}}, {0xEE3, []int{65}}} {
		g := store.Graph(tc.graph)
		if g == nil {
			t.Fatalf("no graph %#x", tc.graph)
		}
		for _, want := range tc.states {
			found := false
			for _, n := range g.Nodes {
				if n.Class != "STUStatescriptStateGamePadVibration" || n.State != want {
					continue
				}
				found = true
				seconds, ok := store.Vibration(n.Field("m_vibration"))
				if !ok || seconds <= 0 {
					t.Fatalf("%#x state %d record length %v %v", tc.graph, want, seconds, ok)
				}
				c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
				inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
				if err != nil {
					t.Fatal(err)
				}
				st := inst.State(n.State)
				st.Begin(0)
				c.RunFrame(1, nil)
				if !st.Active {
					t.Errorf("%#x state %d aborted at begin; the client holds it on for %v s", tc.graph, want, seconds)
				}
			}
			if !found {
				t.Errorf("%#x has no vibration state %d", tc.graph, want)
			}
		}
	}
}
