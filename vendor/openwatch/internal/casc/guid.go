// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package casc

import "math/bits"

// An asset's GUID holds its index in the low 48 bits and its type in bits 48-59: the type less one, its 12 bits
// reversed (DataTool's names, as 0x01B for the graphs, are those types).

// AssetType is the type of an asset GUID.
func AssetType(guid uint64) uint16 {
	return uint16(bits.Reverse16(uint16(guid>>48&0xFFF))>>4) + 1
}

// AssetGUID is the GUID of an asset of that type and index.
func AssetGUID(typ uint16, index uint64) uint64 {
	return uint64(bits.Reverse16(typ-1)>>4)<<48 | index&0xFFFFFFFFFFFF
}
