// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Graph 0x254 n25 (DATA) is the one random muzzle of the install with an m_spreadProgressOverride, param(831) ^ 3, beside 9 shots
// to full spread and min and max spread from variables 229 and 230 (while the global 2337 counts nothing). The shot's progress
// hands the shots' progress to the override (the frame key 0x0A4000000000033F) and the cone takes its value:
// after 3 shots fired from a start of 0, (1/3)^3, not 1/3.
// Catches: the override not read, or read with another input than the shots' progress.
func TestARandomSpreadsConeTakesItsProgressOverride(t *testing.T) {
	g := scripttest.Graphs(t).Graph(0x254)
	if g == nil {
		t.Fatal("no graph 254")
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	values := []runtime.VarValue{{Scope: expr.InstanceScope, ID: 229, Value: 1.0}, {Scope: expr.InstanceScope, ID: 230, Value: 4.0}}
	inst, err := c.Create(g, runtime.NoID, nil, -1, values, false)
	if err != nil {
		t.Fatal(err)
	}
	state := inst.NodeState(g.Node(25))
	s, ok := randomSpreadOf(state, scripttest.Names().Spread())
	if !ok || s.override == nil {
		t.Fatalf("node 25 is no random muzzle with an override (%v, %v)", ok, s.override != nil)
	}
	if s.shots != 9 || s.min != 1 || s.max != 4 {
		t.Fatalf("node 25's muzzle reads %v shots, %v..%v degrees; want 9, 1..4", s.shots, s.min, s.max)
	}
	for _, v := range []struct {
		fired int
		start float64
	}{{3, 0}, {0, 0}, {6, 0.1}, {12, 0}} {
		p := min(1, float32(v.fired)/9+float32(v.start))
		p3 := float32(math.Pow(float64(p), 3))
		want := float32(float32(float32(3*p3)+1) * 0.017453292)
		if got := s.cone(v.fired, v.start); got != want {
			t.Errorf("after %d shots from %v: cone %v, want %v (progress %v overridden to %v)", v.fired, v.start, got, want, p, p3)
		}
	}
}

// A shot's record carries the cone the server lays the shot with when the volley's muzzle is a random model (graph 0x254 n25),
// and none for a ring model (0x13EB n24), whose evaluator draws no cone from the context.
// Catches: a random volley's record sent with no cone, so the other clients lay its copy straight along the aim.
func TestAShotRecordCarriesTheConeItsShotIsLaidWith(t *testing.T) {
	names := scripttest.Names()
	combat := &Combat{cfg: Config{Names: names}}
	for _, v := range []struct {
		graph  int
		node   int
		spread bool
	}{{0x254, 25, true}, {0x13EB, 24, false}} {
		g := scripttest.Graphs(t).Graph(v.graph)
		if g == nil {
			t.Fatalf("no graph %x", v.graph)
		}
		c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: names})
		values := []runtime.VarValue{{Scope: expr.InstanceScope, ID: 229, Value: 1.0}, {Scope: expr.InstanceScope, ID: 230, Value: 4.0}}
		inst, err := c.Create(g, runtime.NoID, nil, -1, values, false)
		if err != nil {
			t.Fatal(err)
		}
		state := inst.NodeState(g.Node(v.node))
		got := combat.recordCone(state, 3)
		if !v.spread {
			if got != 0 {
				t.Errorf("%x n%d: a ring volley's record carries the cone %v", v.graph, v.node, got)
			}
			continue
		}
		s, _ := randomSpreadOf(state, names.Spread())
		if want := s.cone(3, 0); got != want || got == 0 {
			t.Errorf("%x n%d: the record carries %v, the shot is laid with %v", v.graph, v.node, got, want)
		}
	}
}
