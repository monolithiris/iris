// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// flagWorld answers the local view's native with on at the frame frame points to.
type flagWorld struct {
	runtime.BaseWorld
	frame *int
	on    func(frame int) bool
}

func (w *flagWorld) Native(cfg expr.Config, inst *runtime.Instance) expr.Value {
	if cfg["$"] == expr.LocalViewClass {
		return w.on(*w.frame)
	}
	return w.BaseWorld.Native(cfg, inst)
}

// A polled switch keeps its condition's value while every read of the condition answers as before (runtime.Recheck), and
// evaluates it again when a native it read answers otherwise, with no variable written: its subgraph begins on the frame the
// answer turns true.
// Catches: a recheck that keeps a value when a world answer changed, which no write tells.
func TestAPolledSwitchFollowsANativeThatChangesWithNoWrite(t *testing.T) {
	t.Parallel()
	frame := 0
	w := &flagWorld{frame: &frame, on: func(f int) bool { return f >= 3 }}
	entry := node(0, -1, "STUStatescriptEntry", `, "m_outPlug": `+plug(1))
	sw := node(1, 0, "STUStatescriptStateBooleanSwitch", `, "m_condition": {"$": "`+expr.LocalViewClass+`"}, "m_trueSubgraphPlug": `+subgraphPlug(2))
	wait := node(2, 1, "STUStatescriptStateWait", `, "m_timeout": `+floatVar(60))
	c, inst := componentOf(t, victim, w, storeOf(t, graphJSON(1, []int{1, 2}, []int{0}, entry, sw, wait)), nil)
	var on []bool
	for frame = 0; frame < 5; frame++ {
		c.RunFrame(frame, nil)
		on = append(on, inst.State(1).Active)
	}
	want := []bool{false, false, false, true, true}
	for f := range want {
		if on[f] != want[f] {
			t.Fatalf("the subgraph by frame: %v, want %v", on, want)
		}
	}
}
