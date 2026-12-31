// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package clientview

import (
	"encoding/binary"
	"fmt"
	"math"

	"openwatch/internal/bits"
)

// healthComponent is component 51, a body's pools (world.Health): 48 parts of 20 bytes, then fields the model does not read.
const healthComponent = 51

// poolBytes is a part's size.
const poolBytes = 20

// readUpdate reads an update record's components as far as the model knows them (world.Update: a count, then each
// component's index, a pad to the payload's byte, its mask's length, its mask and the fields the mask sets): component 51's
// parts are kept; a record that names another component first is left there, as the model has no reader for it.
func (e *Entity) readUpdate(record []byte, origin int) error {
	r := bits.NewReader(record)
	count := int(r.Bits(8))
	for range count {
		index := int(r.Bits(8))
		if index != healthComponent {
			return r.Err()
		}
		for (origin+r.Pos())&7 != 0 {
			r.Bit()
		}
		mask := make([]byte, r.Bits(8))
		for i := range mask {
			mask[i] = byte(r.Bits(8))
		}
		set := func(k int) bool { return k>>3 < len(mask) && mask[k>>3]&(1<<(k&7)) != 0 }
		for k := range e.Pools {
			if !set(k) {
				continue
			}
			part := make([]byte, poolBytes)
			for i := range part {
				part[i] = byte(r.Bits(8))
			}
			e.Pools[k] = part
		}
		// the fields after the parts: u32, u32, entity (4 bytes), u8, u8
		for k, size := range []int{4, 4, 4, 1, 1} {
			if set(len(e.Pools) + k) {
				r.Bits(8 * size)
			}
		}
		if r.Err() != nil {
			return fmt.Errorf("component 51: %w", r.Err())
		}
	}
	return r.Err()
}

// Health is what an entity's health bar shows on the client, from the parts its create and update records gave it: the sum of the
// current amounts and of the maxima of the parts that have an id and count (byte 17, world.PoolFlags), over health, armour
// and shields. known is false when no record gave the entity a part.
func (c *Client) Health(entity uint32) (now, most float64, known bool) {
	e := c.Entity(entity)
	if e == nil {
		return 0, 0, false
	}
	for _, part := range e.Pools {
		if part == nil {
			continue
		}
		known = true
		if binary.LittleEndian.Uint32(part[0:]) == 0 || part[17] == 0 {
			continue
		}
		most += float64(math.Float32frombits(binary.LittleEndian.Uint32(part[4:])))
		now += float64(math.Float32frombits(binary.LittleEndian.Uint32(part[8:])))
	}
	return now, most, known
}
