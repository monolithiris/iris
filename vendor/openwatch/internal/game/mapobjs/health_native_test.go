// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"os"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/testutil"
)

type payloadLossHost struct {
	Host
	ended int
}

func (h *payloadLossHost) Send(_ *Runner, target uint32, message uint64, _ *runtime.Params, _ uint32) {
	if target == 1 && message == 0x024000000000071B {
		h.ended++
	}
}

func (*payloadLossHost) AddTags(*Runner, uint32, []uint64)    {}
func (*payloadLossHost) RemoveTags(*Runner, uint32, []uint64) {}

func (*payloadLossHost) EntityVar(*Runner, uint32, int) expr.Value { return nil }

// Original-data unit integration of the shared hosted-object health consumer.
// This does not drive a mission or write any mission stage.
func TestInstalledPayloadHealthPoolAndNativeReader(t *testing.T) {
	if os.Getenv("OPENWATCH_TEST_GAME") == "" {
		t.Skip("set OPENWATCH_TEST_GAME to inspect local game data")
	}
	store := scripttest.Graphs(t)
	table, err := LoadTable(testutil.DataDir(t), store, scripttest.Names())
	if err != nil {
		t.Fatal(err)
	}
	var object Object
	for _, placed := range table.Objects(0x08000000000006FE, 0x023000000000000F) {
		if placed.Definition == 0x04000000000017B4 {
			object = placed
			break
		}
	}
	if object.Definition == 0 {
		t.Fatal("original payload 17B4 is absent")
	}
	host := &payloadLossHost{}
	r, err := Start(object, Config{Graphs: store, Names: scripttest.Names(), Mode: 0x023000000000000F, ModeEntity: 1, Host: host})
	if err != nil {
		t.Fatal(err)
	}
	r.Step(0)
	pools, known := r.Pools()
	if !known || pools.Now[0] != 10000 || pools.Most[0] != 10000 {
		t.Fatalf("authored D57 HealthPool: %+v, known %v; want 10000/10000", pools, known)
	}
	var condition any
	var root = r.Roots[0]
	for _, instance := range r.Roots {
		if instance.Graph.Index == 0xD57 {
			root = instance
			condition = instance.Graph.Node(146).Field("m_condition")
		}
	}
	if condition == nil {
		t.Fatal("original D57 n146 condition is absent")
	}
	if got := root.Evaluate(condition, nil); got != false {
		t.Fatalf("full payload satisfies damaged condition: %v", got)
	}
	r.ScriptHealth(-6000)
	if got := root.Evaluate(condition, nil); got != true {
		t.Fatalf("payload at 4000/10000 does not satisfy native health condition: %v", got)
	}
	if value := r.Comp.EntityVar(253, false); value == nil || value.Value() != expr.F32(4000) {
		t.Fatalf("payload health member: %v", value)
	}
	r.ScriptHealth(-4000)
	for frame := 1; frame <= 10; frame++ {
		r.Step(frame)
	}
	if host.ended != 1 {
		t.Fatalf("original D57 death/loss graph sent game-over %d times, want once", host.ended)
	}
}
