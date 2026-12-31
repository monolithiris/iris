// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"encoding/binary"
	"fmt"
	"maps"
	"slices"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// ReplayBag writes the message bag a kind 4 replay installs alongside its camera
// script. The decoder reads the message from the third compact GUID.
func ReplayBag(message uint64, sender uint32, params *runtime.Params) ([]byte, error) {
	if params == nil || len(params.ByID) >= 0x80 {
		return nil, ErrBag
	}
	bag := appendBagGUID([]byte{0, 0}, message)
	bag = append(bag, 0, byte(len(params.ByID)))
	for _, id := range slices.Sorted(maps.Keys(params.ByID)) {
		if id < 0 || id > 0xffff {
			return nil, fmt.Errorf("%w: parameter %d", ErrBag, id)
		}
		bag = appendBagGUID(bag, 0x0A40000000000000|uint64(id))
		switch value := params.ByID[id].(type) {
		case expr.Asset:
			bag = binary.LittleEndian.AppendUint64(append(bag, bagGUID), value.GUID)
		case expr.Entity:
			bag = binary.LittleEndian.AppendUint32(append(bag, bagEntity), value.ID)
		case int:
			bag = append(bag, bagInt)
			if value >= 0 && value < 0x40 {
				bag = append(bag, byte(value))
			} else if value < 0 && value > -0x40 {
				bag = append(bag, 0x80|byte(-value))
			} else {
				bag = binary.LittleEndian.AppendUint64(append(bag, 0xff), uint64(int64(value)))
			}
		default:
			return nil, fmt.Errorf("%w: replay parameter %d has type %T", ErrBag, id, value)
		}
	}
	bag = binary.LittleEndian.AppendUint32(bag, sender)
	return binary.LittleEndian.AppendUint32(bag, params.Instigator), nil
}

func appendBagGUID(bag []byte, guid uint64) []byte {
	mask := len(bag)
	bag = append(bag, 0)
	for i := range 8 {
		if value := byte(guid >> (8 * i)); value != 0 {
			bag[mask] |= 1 << i
			bag = append(bag, value)
		}
	}
	return bag
}
