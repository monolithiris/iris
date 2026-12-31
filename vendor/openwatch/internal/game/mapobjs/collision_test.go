// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// TestCollisionStackPopsEndedPush follows the stock enter and exit: the
// alias falls back to the one pushed before when the top state ends, and the clip stops when the last one ends.
func TestCollisionStackPopsEndedPush(t *testing.T) {
	t.Parallel()
	var c collisionStack
	a := collisionPush{begun: 1, start: 100, alias: 0xA}
	b := collisionPush{begun: 2, start: 200, alias: 0xB}
	c.note([]collisionPush{a}, 100)
	if c.alias != 0xA || c.start != 100 {
		t.Fatalf("after push A: alias %#x start %d", c.alias, c.start)
	}
	c.note([]collisionPush{a, b}, 200)
	if c.alias != 0xB || c.start != 200 {
		t.Fatalf("after push B: alias %#x start %d", c.alias, c.start)
	}
	c.note([]collisionPush{a}, 300)
	if c.alias != 0xA || c.start != 300 {
		t.Fatalf("after B ends: alias %#x start %d, want A restarted at 300", c.alias, c.start)
	}
	c.note(nil, 400)
	if c.alias != 0 {
		t.Fatalf("after A ends: alias %#x, want none", c.alias)
	}
}

// TestCollisionStackSameAliasKeepsClip: a push of the alias playing does not restart it, nor does
// the end of a push below the top.
func TestCollisionStackSameAliasKeepsClip(t *testing.T) {
	t.Parallel()
	var c collisionStack
	a := collisionPush{begun: 1, start: 100, alias: 0xA}
	a2 := collisionPush{begun: 2, start: 200, alias: 0xA}
	c.note([]collisionPush{a}, 100)
	c.note([]collisionPush{a, a2}, 200)
	if c.start != 100 {
		t.Fatalf("same-alias push restarted the clip at %d", c.start)
	}
	c.note([]collisionPush{a2}, 300)
	if c.alias != 0xA || c.start != 100 {
		t.Fatalf("end below the top: alias %#x start %d", c.alias, c.start)
	}
}

func TestRunnerUpdatesCollisionClipWhenStatesAppearAndEnd(t *testing.T) {
	t.Parallel()
	r, inst := collisionRunner(t, 0)
	r.Step(0)

	top := inst.State(0)
	fallback := inst.State(1)
	fallback.Begin(0)
	top.Begin(0)
	r.Step(1)
	if alias, elapsed, ok := r.CollisionClip(); !ok || alias != 0xA || elapsed != 0.016 {
		t.Fatalf("top clip = (%#x, %v, %v), want (0xA, 0.016, true)", alias, elapsed, ok)
	}

	top.End(false)
	r.Step(2)
	if alias, elapsed, ok := r.CollisionClip(); !ok || alias != 0xB || elapsed != 0 {
		t.Fatalf("fallback clip = (%#x, %v, %v), want (0xB, 0, true)", alias, elapsed, ok)
	}

	r.Comp.Destroy(inst)
	r.Step(3)
	if alias, _, ok := r.CollisionClip(); ok {
		t.Fatalf("clip %#x survived its graph", alias)
	}
}

func BenchmarkRunnerStepCollision(b *testing.B) {
	for _, workload := range []struct {
		name   string
		active int
	}{
		{name: "NoPush"},
		{name: "OnePush", active: 1},
		{name: "TwoPushes", active: 2},
	} {
		b.Run(workload.name, func(b *testing.B) {
			r, inst := collisionRunner(b, 64)
			for i := range workload.active {
				inst.State(i).Begin(0)
			}
			r.Step(0)
			b.ReportAllocs()
			for frame := 1; b.Loop(); frame++ {
				r.Step(frame)
			}
		})
	}
}

func collisionRunner(t testing.TB, unrelated int) (*Runner, *runtime.Instance) {
	t.Helper()
	g := &graph.Graph{Index: 1}
	for i, alias := range []string{"0xA", "0xB"} {
		g.States = append(g.States, &graph.Node{
			Pos: i, State: i, Class: collisionAnimation,
			Fields: data.Object{"m_anim": data.Object{"m_animAlias": alias}},
		})
	}
	for range unrelated {
		i := len(g.States)
		g.States = append(g.States, &graph.Node{Pos: i, State: i, Class: setInvisible})
	}
	r := &Runner{}
	r.Comp = runtime.NewComponent(runtime.Config{Names: scripttest.Names(), World: &world{r: r}, Registry: nodes.Shared()})
	inst, err := r.Comp.Create(g, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for i := 2; i < len(g.States); i++ {
		inst.State(i)
	}
	return r, inst
}
