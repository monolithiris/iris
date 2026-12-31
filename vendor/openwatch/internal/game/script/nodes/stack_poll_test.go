// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// wakeCounter is a test state that reads its m_value once at its begin, watching what it read, and counts the wakes of its
// dependency node (DependencyChanged). Its ticks do nothing, so a wake is only a watched variable's change event.
type wakeCounter struct {
	runtime.Base
	wakes *int
}

func (w *wakeCounter) OnBegin()           { w.Evaluate(w.Field("m_value"), true) }
func (w *wakeCounter) DependencyChanged() { *w.wakes++ }
func (w *wakeCounter) Tick()              {}

// A polled stack entry whose m_value reads a world answer pushes again only when a read answers otherwise. In the client,
// the read subscribes the state to the answer's slot and the game wakes the slot on
// its event, never at a tick. A watcher of the variable is woken on the frame the answer changes and on no
// frame the answer holds.
// Catches: a poll that pushes the entry at every tick, which wakes every watcher of the variable each frame.
func TestAPolledStackPushesOnlyWhenItsReadAnswersOtherwise(t *testing.T) {
	t.Parallel()
	frame := 0
	wakes := 0
	w := &flagWorld{frame: &frame, on: func(f int) bool { return f >= 3 }}
	registry := nodes.New()
	registry.State(func(s *runtime.State) runtime.Hooks { return &wakeCounter{Base: runtime.Base{State: s}, wakes: &wakes} },
		"TestWakeCounter")
	store := storeOf(t, graphJSON(1, []int{0, 1}, nil,
		node(0, 0, "STUStatescriptStateStack", `, "m_out_Var": `+dynamicVar(20)+`, "m_value": {"$": "`+expr.LocalViewClass+`"}`),
		node(1, 1, "TestWakeCounter", `, "m_value": `+dynamicVar(20))))
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: w, Registry: registry, Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	inst.State(1).Begin(0)
	c.RunFrame(1, nil) // the first poll pushes: the watcher's begin read the entry with a new evaluation (moved)
	var byFrame []int
	for frame = 2; frame < 7; frame++ {
		before := wakes
		c.RunFrame(frame, nil)
		byFrame = append(byFrame, wakes-before)
	}
	want := []int{0, 1, 0, 0, 0} // frames 2..6, the answer turns true at 3
	for k := range want {
		if byFrame[k] != want[k] {
			t.Fatalf("wakes of #20's watcher by frame from 2: %v, want %v", byFrame, want)
		}
	}
	if got := varOf(inst, 20); got != true {
		t.Fatalf("#20: %v, want the entry's true", got)
	}
}
