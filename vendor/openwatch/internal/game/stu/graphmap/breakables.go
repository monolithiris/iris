// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"sort"

	"openwatch/internal/game/props"
)

// breakables is the record of a map's breakable props, nil for a map with none. The map has a field of breakable zones, one bit for
// each damage zone and 1 for an intact one; props.Placeable.BitFirst and BitCount are the bits a placeable owns. "nbits" is the
// field's length, "defs" the props' definitions in the order the chunk first names them, and "slots" the placeables by first bit.
//
// A slot is a flat list: the place in the chunk, first bit, bit count, place in "defs", 1 for a prop the client makes itself (it has
// a client id) or 0, position (3), rotation (4, w last) and scale (3). Flat for its size: the 20,924 slots of the 81 maps that have
// any take 2.5 MB of JSON in place of 4.3. Two things are not in a slot: that only the client breaks the prop, or nothing does, is
// in its definition's flags (K and X), and the zones' health is kept once for each definition (models.go).
//
// 167 slots on 15 maps share their first bit with another (30 of them bit 0 of map 0xAFE, one bit each); they stay in chunk order, and
// breakables.NewState decides what the runtime makes of them.
func breakables(all []props.Placeable) Object {
	var owners []props.Placeable
	places := map[uint64]int{}
	defs := []any{}
	bits := 0
	for _, p := range all {
		if p.BitCount == 0 {
			continue
		}
		owners = append(owners, p)
		if _, seen := places[p.Definition]; !seen {
			places[p.Definition] = len(defs)
			defs = append(defs, guidText(p.Definition))
		}
		bits = max(bits, int(p.BitFirst)+int(p.BitCount))
	}
	if len(owners) == 0 {
		return nil
	}
	sort.SliceStable(owners, func(i, j int) bool { return owners[i].BitFirst < owners[j].BitFirst })
	slots := make([]any, 0, len(owners))
	for _, p := range owners {
		client := 0
		if p.ClientID != 0 {
			client = 1
		}
		slot := []any{p.Index, int(p.BitFirst), int(p.BitCount), places[p.Definition], client}
		slot = append(slot, floatList(p.Translation[:])...)
		slot = append(slot, floatList(p.Rotation[:])...)
		slots = append(slots, append(slot, floatList(p.Scale[:])...))
	}
	return Object{"nbits": bits, "defs": defs, "slots": slots}
}
