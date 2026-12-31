// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// An aura's instance gets the number of its applications in force as variable 223 with each 0x0F: Cold Snap (0xBCC, aura
// 026C held once per frozen enemy) asks 4 at n2, Rapid Discord (0xBE1, aura 0270, an 8 s life per application) asks 4 at n0.
// A holder that lets go, and an application whose life is over, count no more. Catches: 223 never written (the gates never pass).
func TestAnAurasApplicationsInForceReachItsGraph(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	for _, tc := range []struct {
		name   string
		record uint64
		graph  int
		gate   int
		held   bool
	}{{"Cold Snap", 0x04A000000000026C, 0xBCC, 2, true}, {"Rapid Discord", 0x04A0000000000270, 0xBE1, 0, false}} {
		g := store.Graph(tc.graph)
		if g == nil || g.Node(tc.gate) == nil {
			t.Fatalf("no graph %04X n%d", tc.graph, tc.gate)
		}
		c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x101, World: &runtime.BaseWorld{},
			Registry: nodes.New(), Graphs: store})
		frame := 0
		step := func(frames int) {
			for range frames {
				frame++
				c.RunFrame(frame, nil)
			}
		}
		apply := func(holder int) *runtime.Instance {
			a := runtime.Aura{Record: tc.record, Sender: 0x101, Instigator: 0x101}
			if tc.held {
				a.Holder = holder
			}
			inst := c.ApplyAura(a)
			if inst == nil {
				t.Fatalf("%s: aura %016X refused", tc.name, tc.record)
			}
			step(1)
			return inst
		}
		passes := func(inst *runtime.Instance) bool {
			return expr.Truthy(inst.Evaluate(g.Node(tc.gate).Field("m_condition"), nil))
		}
		var inst *runtime.Instance
		for i := 1; i <= 4; i++ {
			inst = apply(i)
			if got, want := passes(inst), i == 4; got != want {
				t.Fatalf("%s: n%d after %d applications: %v, want %v", tc.name, tc.gate, i, got, want)
			}
		}
		if tc.held {
			c.ReleaseAura(tc.record, 4)
			step(1)
		} else {
			step(9000 / 16) // every life is over
			inst = apply(5)
		}
		if passes(inst) {
			t.Errorf("%s: n%d passes with a holder gone or the lives over", tc.name, tc.gate)
		}
	}
}
