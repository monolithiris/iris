// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"runtime/debug"
	"strings"
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// loopRig is a component over graph data of one graph (1) whose log the caller reads.
func loopRig(t *testing.T, nodeList ...string) (*runtime.Component, *graph.Store, *[]string) {
	t.Helper()
	var lines []string
	store := storeOf(t, graphJSON(1, []int{0}, nil, nodeList...))
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{}, Registry: nodes.New(),
		Graphs: store, Log: func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }})
	return c, store, &lines
}

// runLoop makes graph 1's instance, begins its state 0 and runs frame f; it fails unless the instance stopped.
func runLoop(t *testing.T, c *runtime.Component, store *graph.Store, f int) {
	t.Helper()
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	inst.State(0).Begin(0)
	c.RunFrame(f, nil)
	if !inst.Stopped {
		t.Fatalf("frame %d: the looping instance still runs", f)
	}
}

// oneLine fails unless the log holds exactly one line, and it has want.
func oneLine(t *testing.T, lines []string, want string) {
	t.Helper()
	if len(lines) != 1 || !strings.Contains(lines[0], want) {
		t.Fatalf("log %q, want one line with %q", lines, want)
	}
}

// Catches: plugs followed within each other with no limit. A SetVar whose out plug leads back to its own in plug recursed until
// the goroutine's stack overflowed, a fatal error no recover catches, so every match of the process ended with it. With the
// limit the instance stops, the graph warns once (a second looping instance stops without a line), and the component's frames
// go on.
func TestActionsThatLinkInALoopStopTheirInstance(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(64 << 20)) // without the limit: the overflow in a second, not at 1 GB
	c, store, lines := loopRig(t,
		node(0, 0, "STUStatescriptState", `, "m_onBeginPlug": `+outPlugTo(1)),
		setVarThen(1, 5, 1, 1))
	runLoop(t, c, store, 1)
	runLoop(t, c, store, 2)
	c.RunFrame(3, nil)
	oneLine(t, *lines, "plugs followed more than")
}

// Catches: no cap on the deferred entries a frame runs. A Defer on the tick list (m_scope 3) whose deferred plug aborts it and
// whose abort plug begins it again queued itself again at each run, and RunFrame never returned: the match's goroutine hung.
// With the cap the instance stops, the graph warns once, and the next frames run.
func TestADeferThatQueuesItselfAgainStopsItsInstance(t *testing.T) {
	t.Parallel()
	c, store, lines := loopRig(t,
		node(0, 0, stuname.STUStatescriptStateDefer, `, "m_scope": 3, "m_onDeferredPlug": {"$": "STUStatescriptOutputPlug", "links": [[0, "m_abortPlug"]]}, "m_onAbortPlug": `+plug(0)))
	runLoop(t, c, store, 1)
	runLoop(t, c, store, 2)
	c.RunFrame(3, nil)
	oneLine(t, *lines, "deferred runs in one frame")
}
