// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: "While a button is held" (STUStatescriptStateLogicalButton) dropping an early press. The stock edge handler
// stamps a press of an inactive state with its next activation counter (+0x24c) and time (+0x238); its begin
// then takes the down side (m_onGoingDownPlug + m_downSubgraphPlug) when that press is inside m_earlyPressDuration seconds, even
// with the button already released, and its delay-0 timer goes up the frame after. A press older
// than the window leaves the begin on the up side. Runs every real graph state with a window; >= 3 graphs.
func TestLogicalButtonEarlyPressOnRealGraphs(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	graphs := 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil || graphs >= 8 {
			continue
		}
		for _, si := range data.Lst(g.Fields[stuname.M_logicalButtonStateIndices]) {
			try := func(late bool) (ok, downAtBegin, downAfter bool) {
				c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
				inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
				if err != nil {
					return false, false, false
				}
				c.RunFrame(0, nil)
				s := inst.State(data.Int(si))
				if s == nil || s.Active {
					return false, false, false
				}
				isButton, _, early := nodes.LogicalButtonState(s)
				if !isButton || early < 3*c.FrameMS {
					return false, false, false
				}
				p, _ := nodes.LogicalButtonButton(s)
				c.RunFrame(1, []runtime.Edge{{Button: p, Pressed: true}})
				c.RunFrame(2, []runtime.Edge{{Button: p, Pressed: false}})
				frame := 3
				if late {
					frame = 4 + early/c.FrameMS
				}
				c.RunFrame(frame, nil)
				s.Begin(0)
				_, downAtBegin, _ = nodes.LogicalButtonState(s)
				c.RunFrame(frame+1, nil)
				_, downAfter, _ = nodes.LogicalButtonState(s)
				return s.Active || !downAtBegin, downAtBegin, downAfter
			}
			ok, down, after := try(false)
			if !ok {
				continue
			}
			if !down {
				t.Fatalf("graph %d state %d: begin after an early press took the up side", index, data.Int(si))
			}
			if after {
				t.Fatalf("graph %d state %d: early press with the button released stayed down a frame later", index, data.Int(si))
			}
			if _, lateDown, _ := try(true); lateDown {
				t.Fatalf("graph %d state %d: a press older than "+stuname.M_earlyPressDuration+" took the down side", index, data.Int(si))
			}
			graphs++
			break
		}
	}
	if graphs < 3 {
		t.Fatalf("early press checked in %d graphs, want >= 3", graphs)
	}
}

// Catches: the early-press window compared in whole ms. The stock begin compares single floats, (now - press) * 0.001
// against the duration, so a 0.02 s window ends at 19 ms.
func TestLogicalButtonEarlyPressComparesSingleFloats(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		ms      int
		seconds float64
		inside  bool
	}{{150, 0.15, true}, {151, 0.15, false}, {19, 0.02, true}, {20, 0.02, false}, {0, 0, true}, {1, 0, false}} {
		if got := nodes.EarlyPressInside(c.ms, c.seconds); got != c.inside {
			t.Errorf("%d ms after the press, window %v s: inside %v, want %v", c.ms, c.seconds, got, c.inside)
		}
	}
}
