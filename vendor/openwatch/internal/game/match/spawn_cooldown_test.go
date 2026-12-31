// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: a new-form spawn request held for its post-fill cooldown after every allocation, and never after its budget filled.
// Storm Rising's 0x1B61 n16 authors a regular cooldown of 0.25 s and a post-fill one of 1 s: it allocates every 0.25 s
// until its budget is full, then waits 1 s, once per fill (spawn.storm.cooldown; INFERRED order, see spawnCooldown).
func TestASpawnRequestWaitsItsRegularCooldownAfterAnAllocationAndItsPostFillOnceFull(t *testing.T) {
	t.Parallel()
	g := scripttest.Graphs(t).Graph(0x1B61)
	if g == nil {
		t.Fatal("no graph 1B61")
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, World: &runtime.BaseWorld{}, Registry: runtime.NewRegistry(), Names: scripttest.Names(), Graphs: scripttest.Graphs(t)})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var s *runtime.State
	for _, n := range g.Nodes {
		if n != nil && n.Pos == 16 {
			s = inst.State(n.State)
		}
	}
	if s == nil || s.Node.Class != "STUStatescriptStateRegisterSpawnRequest" {
		t.Fatalf("0x1B61 n16 is no spawn request: %v", s)
	}
	m := &Match{random: expr.NewRand(1), now: 10}
	j := &spawnJob{state: s}
	m.spawnJobAllocated(j)
	if got := j.next - m.now; got != 0.25 {
		t.Fatalf("after an allocation it waits %v s, want the regular 0.25", got)
	}
	m.now = 10.25
	j.next = m.now + 0.1 // the try's own retry (stepSpawnJob)
	m.spawnJobFilled(j)
	if got := j.next - m.now; got != 1 {
		t.Fatalf("once its budget is full it waits %v s, want the post-fill 1", got)
	}
	m.now, j.next = 11.25, 11.35
	m.spawnJobFilled(j)
	if got := j.next - m.now; got > 0.11 {
		t.Errorf("a second try in the same fill waits %v s again, want the retry alone", got)
	}
}
