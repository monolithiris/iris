// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// lackedCensus is a census that keeps the graphs it is told the data lacks.
type lackedCensus struct {
	mu     sync.Mutex
	lacked []string
}

func (*lackedCensus) Asked(*runtime.Instance, *graph.Node, string, bool) {}
func (*lackedCensus) Ran(*runtime.Instance, *graph.Node, bool)           {}

func (c *lackedCensus) LackedGraph(asker string, index int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lacked = append(c.lacked, fmt.Sprintf("%s %04X", asker, index))
}

// launchWorld launches on its own component.
type launchWorld struct {
	runtime.BaseWorld
	comp *runtime.Component
}

func (w *launchWorld) LaunchOn(uint32) *runtime.Component { return w.comp }

// Catches: a graph the data lacks skipped with no trace in the census (a PlayScript's only in a log line written when the
// world's Warner has a log), so a graph missing from the graph data could not be seen in a census of a run. A PlayScript of
// graph 0x7777, which the data does not hold, is told to the census with its class.
func TestAPlayScriptOfAGraphTheDataLacksIsToldToTheCensus(t *testing.T) {
	heard := &lackedCensus{}
	runtime.Census = heard
	defer func() { runtime.Census = nil }()
	w := &launchWorld{}
	entryThen(t, w, actionNode(1, "STUStatescriptActionPlayScript", `, "m_script": {"m_graph": "0x0580000000007777"}, "m_targets": {"$": "STUConfigVarGetOwner"}`), nil)
	if want := []string{"STUStatescriptActionPlayScript 7777"}; !slices.Equal(heard.lacked, want) {
		t.Errorf("the census heard %q, want %q", heard.lacked, want)
	}
}
