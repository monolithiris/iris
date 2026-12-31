// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"slices"

	"openwatch/internal/game/script/graph"
)

// Volume is a placeable's damage area as the install gives it. No rule of the client acts on it: it is the server that kills a
// body inside it. The amount and flags are the instance data's; any amount but 0 is read as lethal (HYPOTHESIS; docs/MAP-OBJECTS.md, "Kill volumes").
type Volume struct {
	Placeable  int
	Identifier uint64 // the mode identifier a game mode must list for the volume to stand; 0: every mode
	Amount     float64
	Flags      [2]byte
	Boxes      []Box
}

// Lethal reports whether a body inside the volume dies.
func (v Volume) Lethal() bool { return v.Amount != 0 }

// Inside reports whether a point is in any of the volume's boxes.
func (v Volume) Inside(p [3]float64) bool {
	for _, b := range v.Boxes {
		if b.Contains(p) {
			return true
		}
	}
	return false
}

// Entry is where along from..to (0..1) the segment first enters the volume's area, as the client's area entry (the
// least over its shapes, graph.AreaEntry); false when it enters none.
func (v Volume) Entry(from, to [3]float64) (float64, bool) { return graph.AreaEntry(v.Boxes, from, to) }

// volumesOf reads the damage areas out of the graph data, by map. Without graph data (nil) the result is empty, not nil.
func volumesOf(graphs *graph.Store) map[uint64][]Volume {
	byMap := map[uint64][]Volume{}
	if graphs == nil {
		return byMap
	}
	for _, mapGUID := range graphs.MapsWithKillVolumes() {
		var volumes []Volume
		for _, record := range graphs.KillVolumes(mapGUID) {
			volumes = append(volumes, volumeOf(record))
		}
		byMap[mapGUID] = volumes
	}
	return byMap
}

func volumeOf(record graph.KillVolume) Volume {
	return Volume{
		Placeable:  record.Placeable,
		Identifier: record.Identifier,
		Amount:     record.Amount,
		Flags:      record.Flags,
		Boxes:      record.Area,
	}
}

// EveryVolume is all the damage areas of a map, the harmless ones and those of any game mode with them. The list is the table's own:
// it is not to be changed.
func (t *Table) EveryVolume(mapGUID uint64) []Volume {
	if t == nil {
		return nil
	}
	return t.volumes[mapGUID]
}

// Barring reports whether the client's query counts the volume: it tests the instance's byte +0x1C, Flags[0].
func (v Volume) Barring() bool { return v.Flags[0] != 0 }

// BarringVolumes are the volumes the client's query counts that stand on a map in a game mode: the rule of KillVolumes
// but for the amount, which the query does not read.
func (t *Table) BarringVolumes(mapGUID, mode uint64) []Volume {
	if t == nil {
		return nil
	}
	var kept []uint64
	if t.modes != nil {
		kept = t.modes.ModeIdentifiers(mode, true)
	}
	var out []Volume
	for _, v := range t.volumes[mapGUID] {
		if v.Barring() && len(v.Boxes) > 0 && (v.Identifier == 0 || slices.Contains(kept, v.Identifier)) {
			out = append(out, v)
		}
	}
	return out
}

// KillVolumes are the lethal volumes that stand on a map in a game mode: the ones that need no mode identifier and the ones whose
// identifier the mode lists (the layer rule of Objects).
func (t *Table) KillVolumes(mapGUID, mode uint64) []Volume {
	if t == nil {
		return nil
	}
	var kept []uint64
	if t.modes != nil {
		kept = t.modes.ModeIdentifiers(mode, true)
	}
	var out []Volume
	for _, v := range t.volumes[mapGUID] {
		if v.Lethal() && len(v.Boxes) > 0 && (v.Identifier == 0 || slices.Contains(kept, v.Identifier)) {
			out = append(out, v)
		}
	}
	return out
}
