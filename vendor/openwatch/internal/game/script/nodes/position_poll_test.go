// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"encoding/json"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// movingWorld is a world whose entities stand where at says, frame by frame.
type movingWorld struct {
	runtime.BaseWorld
	frame *int
	at    func(frame int) expr.Vec3
}

func (w *movingWorld) Position(uint32) expr.Vec3 { return w.at(*w.frame) }

// A state whose expression reads an entity's position re-checks every update: the client's position getter (context vt+0xF0,
// , and) calls with the asking state first, which puts it
// on its instance's poll list. Widowmaker's 0x5A n106 (state 50,
// dist((#1221 ? #1220 : #431), owner()) < 2.0) reads no variable that changes in the pull: the client began its explosion
// n105 (state 49) when she came within 2 m (live key key-000a-901 C 3015 +49), the server never did.
// Catches: a switch on an entity's place re-checked only when one of its variables is written.
func TestASwitchOnAnEntitysPlaceRechecksEveryUpdate(t *testing.T) {
	t.Parallel()
	real := scripttest.Graphs(t).Graph(0x5A).Node(106)
	if real == nil || real.Class != "STUStatescriptStateBooleanSwitch" {
		t.Fatal("no 0x5A n106 switch in the graph data")
	}
	condition, err := json.Marshal(real.Fields["m_condition"])
	if err != nil {
		t.Fatal(err)
	}
	frame := 0
	w := &movingWorld{frame: &frame, at: func(f int) expr.Vec3 { return expr.Vec3{Z: 10 - 3*float64(f)} }}
	entry := node(0, -1, "STUStatescriptEntry", `, "m_outPlug": `+plug(1))
	sw := node(1, 0, "STUStatescriptStateBooleanSwitch", `, "m_condition": `+string(condition)+`, "m_trueSubgraphPlug": `+subgraphPlug(2))
	boom := node(2, 1, "STUStatescriptStateWait", `, "m_timeout": `+floatVar(5))
	c, inst := componentOf(t, victim, w, storeOf(t, graphJSON(1, []int{1, 2}, []int{0}, entry, sw, boom)),
		[]runtime.VarValue{{Scope: expr.InstanceScope, ID: 431, Value: expr.Vec3{}}})
	began := -1
	for frame = 0; frame < 6 && began < 0; frame++ {
		c.RunFrame(frame, nil)
		if inst.State(1).Active {
			began = frame
		}
	}
	// 10 m away at frame 0, 3 m closer each frame: under 2 m from frame 3 (1 m)
	if began != 3 {
		t.Fatalf("the switch's subgraph began at frame %d, want 3 (the first frame within 2 m)", began)
	}
}
