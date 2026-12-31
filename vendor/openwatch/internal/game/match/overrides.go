// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// graphSwaps are the graph tables (STUStatescriptStateManageScripts) the mode's graph holds on, after commit c6a7e5c6
// (match/overrides.go): which graphs the match's bodies and made entities run in place of their definitions' own, and which
// they run besides. A later table wins for a graph two of them replace. It is a driver.GraphSwaps, read when a body or an
// entity makes its instances (bodyscript.go, botfire.go, made.go).
type graphSwaps struct {
	order  []*runtime.State
	tables map[*runtime.State]nodes.GraphOverride
}

var _ driver.GraphSwaps = (*graphSwaps)(nil)

// set takes a table the mode's graph holds on (on) or lets go (modescript.Config.OverrideGraphs).
func (g *graphSwaps) set(key *runtime.State, o nodes.GraphOverride, on bool) {
	if !on {
		delete(g.tables, key)
		g.order = slices.DeleteFunc(g.order, func(k *runtime.State) bool { return k == key })
		return
	}
	if g.tables == nil {
		g.tables = map[*runtime.State]nodes.GraphOverride{}
	}
	if _, had := g.tables[key]; !had {
		g.order = append(g.order, key)
	}
	g.tables[key] = o
}

// Replacement implements driver.GraphSwaps.
func (g *graphSwaps) Replacement(index int) int {
	for i := len(g.order) - 1; i >= 0; i-- {
		if r, ok := g.tables[g.order[i]].Replace[index]; ok {
			return r
		}
	}
	return index
}

// Added implements driver.GraphSwaps.
func (g *graphSwaps) Added(definition uint64) []int {
	var out []int
	for _, key := range g.order {
		for _, index := range g.tables[key].Added[definition] {
			if !slices.Contains(out, index) {
				out = append(out, index)
			}
		}
	}
	return out
}
