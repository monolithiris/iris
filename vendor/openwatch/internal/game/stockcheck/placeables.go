// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"fmt"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu/graphmap"
)

// Placeable entity-index validation: a map's flat placeable vector stores entity chunk records (chunk 0x0B)
// starting at graphmap.FirstEntities (after lights 0x09 and areas 0x0A) for Count entries. Indices outside
// [first, first+count-1] or -1 are rejected with error 0x4012F or 0x4012D.

const chunkEntities = 0x0B

// Placeables are, per map GUID (0x08...), the first entity index and the entity chunk's record count.
type Placeables struct {
	First, Count map[uint64]int
}

// NewPlaceables reads the maps' first entities and entity chunk counts from the install.
func NewPlaceables(src graphmap.Source) *Placeables {
	p := &Placeables{Count: map[uint64]int{}}
	p.First, _ = graphmap.FirstEntities(src)
	for _, g := range src.OfType(graphmap.TypeMapChunk) {
		if g>>32&0xFFFF != chunkEntities {
			continue
		}
		raw, err := src.Open(g)
		if err != nil {
			continue
		}
		if n, err := graphmap.ChunkCount(raw); err == nil {
			p.Count[guidname.TypeMap|g&0xFFFFFFFF] = n
		}
	}
	return p
}

// Check returns the stock reader's refusal of a placeable create of the index on the map, nil when it takes it or when
// the map's table is not known.
func (p *Placeables) Check(mapGUID uint64, index uint32) error {
	first, ok1 := p.First[mapGUID]
	count, ok2 := p.Count[mapGUID]
	if !ok1 || !ok2 {
		return nil
	}
	i := int64(index)
	switch {
	case index == 0xFFFFFFFF:
		return fmt.Errorf("0x4012F Missing placeable state %d: invalid index -1", index)
	case i < int64(first):
		return fmt.Errorf("0x4012D Mismatched placeable type: index %d is before map %016X's first entity %d (non-entity record)", index, mapGUID, first)
	case i >= int64(first+count):
		return fmt.Errorf("0x4012F/0x4012D placeable %d is past map %016X's entities %d..%d", index, mapGUID, first, first+count-1)
	}
	return nil
}
