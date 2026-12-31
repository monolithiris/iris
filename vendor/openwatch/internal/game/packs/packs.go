// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package packs is what is particular to the health packs of a map; the objects themselves are run by package mapobjs.
//
// How a pack works:
// - The pad's graph (0x216 large, 0x217 small) plays 0x46 with the heal, the respawn time and the visible pack's
// definition. 0x46's variable 0x1D3 is 1 while the pack is there; while it is, a CreateEntity state keeps the visible
// pack in the world and a pickup volume (radius 0.7, 0.5 m above the pad) waits to be touched.
// - A hurt body's own graph (0x33) finds the volume and sends the pad the game message 0x643. The pad checks that the pack
// is there and the sender alive, gives it its heal (ModifyHealth), drops the volume and the visible pack, and refills
// 0x1D3 from 0 to 1 over the respawn time, when it all returns.
package packs

import (
	"slices"

	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// The pad definitions' root graphs: 0x216 plays the pack's graph 0x46 for a large pack, 0x217 for a small one.
const (
	LargeRoot = 0x216
	SmallRoot = 0x217
	PackGraph = 0x46
)

// Variables of the pack's graph.
const (
	Available = 467  // 0x1D3: 1 while the pack is there, synced
	HealVar   = 199  // 0xC7
	Respawn   = 384  // 0x180: the respawn time in s, synced
	Remaining = 7459 // 0x1D23: the seconds left
	Hacker    = 6396 // 0x18FC: the body that hacked the pack
)

// IsPad reports whether an object is a health pack pad.
func IsPad(o mapobjs.Object) bool {
	_, large := o.Runs(LargeRoot)
	_, small := o.Runs(SmallRoot)
	return large || small
}

// Kind is what a pad's filter word (component 26) says it is: bit 29. The server picks the word, as a client knows a pad by nothing
// but its create. The client tells a pack by the target tags of the pad's definition (0xFC2 and 0xFC3 carry 0x29B and 0x29C): the
// EMP's search (0x0B31 pos 40) asks for a kind in 0x20000040 and its condition takes a target tagged 0x29C for a pack, which then
// keeps the hacked status for 60 s (0x0B1F pos 46).
//
// HYPOTHESIS: bit 29 is the kind of the map objects that abilities act on. The one other filter of the install that names it is a
// snowball mode's client-only search (0x0CD4 pos 103), for objects tagged 0x352, and the EMP's second bit, 6, is in every hero
// body's word. Refuted by a retail create of a pad whose word lacks bit 29.
const Kind uint64 = 0x20000000

// Pads are the health pack pads that stand on a map in a mode, in the order of the map's entity chunk. They are found among the
// placeables that run a graph (graph.Store.Placed); one with an identifier stands only in a mode that lists it. first is the map's
// first entity, which a pad's place in the chunk is counted from. The tags are the placement's, or its definition's where it has none
// (graph.Store.Points). A pad gets no variables: its root graph starts the pack's graph and hands it the heal, the respawn time and
// the visible pack.
func Pads(store *graph.Store, mode graph.Mode, mapGUID uint64, first int) []mapobjs.Object {
	points := store.Points(mapGUID)
	tags := make(map[int][]uint64, len(points))
	for i := range points {
		tags[points[i].Index] = points[i].Tags
	}
	var pads []mapobjs.Object
	for _, p := range store.Placed(mapGUID) {
		if p.Identifier != 0 && !slices.Contains(mode.Identifiers, p.Identifier) {
			continue
		}
		for _, g := range p.Graphs {
			if g.Graph != LargeRoot && g.Graph != SmallRoot {
				continue
			}
			pads = append(pads, mapobjs.Object{
				Placeable: p.Index + first, Definition: p.Definition, Identifier: p.Identifier,
				Position: p.Position, Rotation: p.Rotation, Scale: [3]float64{1, 1, 1},
				Graphs: []mapobjs.Graph{{Index: g.Graph}}, Tags: tags[p.Index], Kind: Kind,
			})
			break
		}
	}
	return pads
}

// Here reports whether a pad's pack is there to be taken.
func Here(pad *mapobjs.Runner) bool {
	inst := pad.Instance(PackGraph)
	if inst == nil {
		return false
	}
	v := inst.FindVar(0, Available, false)
	return v != nil && expr.Float(v.Value()) >= 1
}

// Visible is the entity of a pad's visible pack, 0 while the pack is away.
func Visible(pad *mapobjs.Runner) uint32 {
	if spawned := pad.Spawned(); len(spawned) > 0 {
		return spawned[0]
	}
	return 0
}
