// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// GraphOverride is what one graph table holds.
type GraphOverride struct {
	// Replace maps a graph index to the graph that runs in place of it.
	Replace map[int]int
	// Added maps an entity definition's GUID to the graphs it runs besides its own, in the table's order.
	Added map[uint64][]int
}

// Empty says the table holds nothing.
func (o GraphOverride) Empty() bool { return len(o.Replace) == 0 && len(o.Added) == 0 }

// GraphOverrideWorld is a world whose engine applies a graph table: on is true when the state begins (o is what it holds), false
// when it ends (o is empty). key is the state that holds the table.
type GraphOverrideWorld interface {
	OverrideGraphs(key *runtime.State, o GraphOverride, on bool)
}

// graphIndexMask is the part of a graph reference that is the graph's index.
const graphIndexMask = 0xFFFFFFFFFFFF

func registerGraphOverrides(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &graphTable{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateManageScripts)
}

// graphTable is the graph table STUStatescriptStateManageScripts, after commit c6a7e5c6 (nodes/graph_overrides.go). A game
// mode's graph begins it near its start (0x0CE4 pos 131, 0x0F9D pos 212, 0x112A pos 168, 203, 204 and 240, 0x1A59 pos 368,
// 0x2250 pos 0: MEASURED, its 8 nodes, all in mode graphs), and its m_entries are two kinds of pair:
//
// - STUStatescriptManageScriptsEntryReplace {m_withThisScript, m_replaceThisScript}, two graph references: m_replaceThisScript is a graph of a body of the data (in 0x0CE4 the
// graphs 0x5E6, 0x64A and 0xD97 of one hero's body; in 0x0F9D 0x266, 0x277, 0x73A, 0x776 and the common 0x43; in 0x1A59 0xCA
// and 0x6E) and m_withThisScript one that only the mode's graph names: the body runs the second in place of the first.
// - STUStatescriptManageScriptsEntryAdd {m_addThisScript graph, m_forThisEntityDef entity definition}: the definition's body (0x4..1C0 and 0x4..8BA, bodies of the
// data, in 0x112A and 0x2250) runs the graph besides its own; three graphs name one body, which a replacement could not do.
//
// The state tells its world what it holds while it is on and takes it back at its end; the engine reads the tables when it makes
// a body's instances (driver.GraphSwaps), so a body made while one is on runs its graphs. CODE: the client names the
// entries' field hashes only in their schema registration, so where it applies them was not found.
// HYPOTHESIS (docs/KNOWN-GAPS.md, gap-modes): the engine applies a table to the bodies made while it is on, a replacement in the
// original's slot with the original's variable overrides and an addition with none; refuted by a recorded client whose body in
// such a mode runs the original graph, or the replacement under another instance id.
type graphTable struct {
	runtime.Base
	told bool
}

func (g *graphTable) OnEnter() {
	world, ok := g.Inst.Comp.World.(GraphOverrideWorld)
	if !ok {
		return
	}
	o := GraphOverride{Replace: map[int]int{}, Added: map[uint64][]int{}}
	for _, entry := range data.Lst(g.Field("m_entries")) {
		e := data.Obj(entry)
		if definition := data.GUID(data.Obj(e[stuname.M_forThisEntityDef])["m_entityDef"]); definition != 0 {
			if index := graphReference(e[stuname.M_addThisScript]); index >= 0 {
				o.Added[definition] = append(o.Added[definition], index)
			}
			continue
		}
		replacement, original := graphReference(e[stuname.M_withThisScript]), graphReference(e[stuname.M_replaceThisScript])
		if replacement >= 0 && original >= 0 && replacement != original {
			o.Replace[original] = replacement
		}
	}
	if o.Empty() {
		return
	}
	g.told = true
	world.OverrideGraphs(g.State, o, true)
}

func (g *graphTable) OnEnd(finished bool) {
	if !g.told {
		return
	}
	g.told = false
	if world, ok := g.Inst.Comp.World.(GraphOverrideWorld); ok {
		world.OverrideGraphs(g.State, GraphOverride{}, false)
	}
}

// graphReference is the index a graph reference object names ({m_graph}), -1 for none.
func graphReference(ref any) int {
	id := data.GUID(data.Obj(ref)["m_graph"])
	if id == 0 {
		return -1
	}
	return int(id & graphIndexMask)
}
