// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"fmt"

	"openwatch/internal/game/guidname"
)

// The kinds of map chunk whose placeables come before the server's entities. The client puts all placeables of a map in one flat list,
// kind after kind, without eight of the kinds: 1 to 6, 15 and 16 (0x1b42900, by the table of descriptors at 0x2e26ce0). What is
// left before the entity chunk (0x0B) are the lights and the areas, and each of those chunks has its count of records in its first
// u32. An entity is therefore named by its place in its chunk plus the two counts; the client makes the same sum at 0x1b42990 and
// keeps it as the place of the first record of type 9. MEASURED 2026-10-14: on 95 of 95 maps it is the first entity the C++
// server had from an extracted table.
const (
	chunkLights = 0x09
	chunkAreas  = 0x0A
)

// ChunkGUID is the GUID of a map's chunk of a kind: the type TypeMapChunk from bit 48, the kind from bit 32, and the low 32 bits of
// the map's GUID.
func ChunkGUID(kind, mapGUID uint64) uint64 {
	return TypeMapChunk<<48 | kind<<32 | mapGUID&0xFFFFFFFF
}

// ChunkCount is how many records a map chunk has, its first u32.
func ChunkCount(chunk []byte) (int, error) {
	if len(chunk) < 4 {
		return 0, fmt.Errorf("a chunk of %d bytes has no count", len(chunk))
	}
	return int(binary.LittleEndian.Uint32(chunk)), nil
}

// FirstEntities are the first entity of each map, by map GUID (0x08...), from the lights and areas chunks the source lists; a map
// that has one of the two only counts the other as 0. A map with a chunk that does not read is left out and named in the issues,
// for a wrong number would misname every entity of it.
func FirstEntities(src Source) (map[uint64]int, []string) {
	counts := map[uint64]int{}
	broken := map[uint64]bool{}
	var issues []string
	for _, g := range src.OfType(TypeMapChunk) {
		if kind := g >> 32 & 0xFFFF; kind != chunkLights && kind != chunkAreas {
			continue
		}
		mapGUID := guidname.TypeMap | g&0xFFFFFFFF
		raw, err := src.Open(g)
		n := 0
		if err == nil {
			n, err = ChunkCount(raw)
		}
		if err != nil {
			broken[mapGUID] = true
			issues = append(issues, fmt.Sprintf("map chunk %016X: %v", g, err))
			continue
		}
		counts[mapGUID] += n
	}
	for g := range broken {
		delete(counts, g)
	}
	return counts, issues
}
