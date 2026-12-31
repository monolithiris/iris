// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"cmp"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// censusEnv names the file a test run writes its per-world census to (runtime.Census): OW_CENSUS_OUT=<file>.tsv with a test
// by name, a snapshot test for a mission's whole run. Not set: no census, and the runtime counts nothing.
const censusEnv = "OW_CENSUS_OUT"

// worldCensus is the run's runtime.CensusSink: per kind (a config var asked, a node unmodelled or a stub), world and class,
// how often, how often unanswered, and the first graph and node of it.
type worldCensus struct {
	mu   sync.Mutex
	rows map[censusKey]*censusRow
}

type censusKey struct{ kind, world, class string }

type censusRow struct {
	asked, unanswered int
	sample            string // the graph and node of the first unanswered ask (of the first ask while none was)
	unansweredSample  bool
}

// The kinds of a census row.
const (
	censusConfigVar  = "configvar"
	censusUnmodelled = "unmodelled"
	censusStub       = "stub"
	censusClientOnly = "clientonly"
	censusLacked     = "lackedgraph" // a graph asked for by index that the data does not hold: world the asker, class the graph
)

// censusWorld names a component's world: the mode's (mode), a map object's (mapobj), a made entity's (made), a unit's body
// (unit: a body with an AI's tuning, driver.BodyWorld.AIValues) and a player's or hero bot's body (body); else its Go type.
func censusWorld(w runtime.World) string {
	switch x := w.(type) {
	case *modescript.World:
		return "mode"
	case *driver.BodyWorld:
		if x.AIValues != nil {
			return "unit"
		}
		return "body"
	}
	switch reflect.TypeOf(w) {
	case mapobjs.WorldType():
		return "mapobj"
	case entities.WorldType():
		return "made"
	}
	return fmt.Sprintf("%T", w)
}

func censusPlace(inst *runtime.Instance, node *graph.Node) string {
	g := "?"
	if inst.Graph != nil {
		g = fmt.Sprintf("%04X", inst.Graph.Index)
	}
	if node == nil {
		return g
	}
	return fmt.Sprintf("%s n%d", g, node.Pos)
}

func (c *worldCensus) add(kind string, inst *runtime.Instance, node *graph.Node, class string, answered bool) {
	key := censusKey{kind, censusWorld(inst.Comp.World), class}
	c.mu.Lock()
	defer c.mu.Unlock()
	row := c.rows[key]
	if row == nil {
		row = &censusRow{}
		c.rows[key] = row
	}
	row.asked++
	if !answered {
		row.unanswered++
	}
	if row.sample == "" || !answered && !row.unansweredSample {
		row.sample, row.unansweredSample = censusPlace(inst, node), !answered
	}
}

// Asked implements runtime.CensusSink.
func (c *worldCensus) Asked(inst *runtime.Instance, at *graph.Node, class string, answered bool) {
	c.add(censusConfigVar, inst, at, class, answered)
}

// Ran implements runtime.CensusSink. A client-only node the server runs is its own kind: the client models it, the server
// is not expected to.
func (c *worldCensus) Ran(inst *runtime.Instance, node *graph.Node, stub bool) {
	kind := censusUnmodelled
	switch {
	case node.ClientOnly:
		kind = censusClientOnly
	case stub:
		kind = censusStub
	}
	c.add(kind, inst, node, node.Class, false)
}

// LackedGraph implements runtime.LackedGraphSink: one row per asker and graph the data lacks.
func (c *worldCensus) LackedGraph(asker string, index int) {
	key := censusKey{censusLacked, asker, fmt.Sprintf("%04X", index)}
	c.mu.Lock()
	defer c.mu.Unlock()
	row := c.rows[key]
	if row == nil {
		row = &censusRow{sample: key.class}
		c.rows[key] = row
	}
	row.asked++
	row.unanswered++
}

// write writes the census as a table ranked by use within each kind: kind, world, class, asked (or ran), unanswered,
// sample.
func (c *worldCensus) write(path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	keys := make([]censusKey, 0, len(c.rows))
	for k := range c.rows {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b censusKey) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), -cmp.Compare(c.rows[a].asked, c.rows[b].asked),
			-cmp.Compare(c.rows[a].unanswered, c.rows[b].unanswered), cmp.Compare(a.world, b.world), cmp.Compare(a.class, b.class))
	})
	var b strings.Builder
	b.WriteString("kind\tworld\tclass\tasked\tunanswered\tsample\n")
	for _, k := range keys {
		r := c.rows[k]
		fmt.Fprintf(&b, "%s\t%s\t%s\t%d\t%d\t%s\n", k.kind, k.world, k.class, r.asked, r.unanswered, r.sample)
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}
