// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"sort"
)

// TypeMap is a map's asset.
const TypeMap = 0x800

// mapEntityOffset is where a map asset holds its own entity definition.
// 22 of the 1.74 install's 130 maps set it (Numbani 1D4/751 -> 003:F4A, Route 66 5BB -> 1594, Lijiang 662 -> 12E0, ...).
// The stock client never reads it (cv16-cv18: MAPDATA on_load skips it, no res_get/res_acquire call site loads a GUID
// from [x+0xF0]), while its graphs (1E1, B5, 10F, 7EE, 29, ...) are shared graphs with ClientOnly presentation nodes
// (mapent.sh): the server makes the entity and sends its create, the client runs it from that create (kb map-asset-entity).
const mapEntityOffset = 0xF0

// MapEntities are the maps' own entity definitions, by map GUID text, and the definitions they name (sorted, each once): every 002
// asset whose +0xF0 is a 003 GUID.
func MapEntities(src Source) (byMap map[string]string, definitions []uint64) {
	byMap = map[string]string{}
	seen := map[uint64]bool{}
	for _, g := range src.OfType(TypeMap) {
		raw, err := src.Open(g)
		if err != nil || len(raw) < mapEntityOffset+8 {
			continue
		}
		def := binary.LittleEndian.Uint64(raw[mapEntityOffset:])
		if def>>48&0xFFF != TypeEntity || def == 0xFFFFFFFFFFFFFFFF {
			continue
		}
		byMap[guidText(g)] = guidText(def)
		if !seen[def] {
			seen[def] = true
			definitions = append(definitions, def)
		}
	}
	sort.Slice(definitions, func(i, j int) bool { return definitions[i] < definitions[j] })
	return byMap, definitions
}
