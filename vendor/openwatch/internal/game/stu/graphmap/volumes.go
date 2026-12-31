// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"
	"slices"

	"openwatch/internal/game/props"
)

// killVolumes are the records of a map's damage areas (props.DamageArea) in chunk order, each with the shapes of the area it
// names, from the map's own area chunk; first is the map's first entity. The keys are the graph cache's (graph.Store.KillVolumes
// reads them). What does not read is told in the issues, and its volumes stay without shapes.
func killVolumes(src Source, mapGUID uint64, all []props.Placeable, first int) ([]any, []string) {
	if !slices.ContainsFunc(all, func(p props.Placeable) bool { return p.Damage != nil }) {
		return nil, nil // most maps: their area chunk is not opened
	}
	var volumes []any
	var issues []string
	areas, err := readAreas(src, mapGUID)
	if err != nil {
		issues = append(issues, fmt.Sprintf("kill volumes of map %s: the area chunk: %v", guidText(mapGUID), err))
	}
	for _, p := range all {
		damage := p.Damage
		if damage == nil {
			continue
		}
		shapes := areas[damage.Area]
		if len(shapes) == 0 {
			issues = append(issues, fmt.Sprintf("kill volume %d of map %s: its area %s is not in the map's area chunk", p.Index+first, guidText(mapGUID), damage.Area.Text()))
		}
		volumes = append(volumes, Object{
			"placeable":  p.Index + first,
			"identifier": guidText(p.Identifier),
			"amount":     float32Value(damage.Amount),
			"flags":      []any{int(damage.Flags[0]), int(damage.Flags[1])},
			"area":       areaRecord(shapes),
		})
	}
	return volumes, issues
}

// readAreas opens and reads a map's area chunk. With an error it still gives the areas read before the fault.
func readAreas(src Source, mapGUID uint64) (map[[16]byte][]box, error) {
	raw, err := src.Open(ChunkGUID(chunkAreas, mapGUID))
	if err != nil {
		return nil, err
	}
	return areasOf(raw)
}
