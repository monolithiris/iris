// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Read-only bundle (type 09C) reader.

package casc

import (
	"encoding/binary"
	"sort"
)

// BundleAsset identifies one asset in a specific manifest scope.
type BundleAsset struct {
	GUID     uint64
	Manifest string
}

// Bundle holds the assets of one type 09C file.
type Bundle struct {
	assets map[uint64][]byte
}

// parseBundle reads a bundle; sizeOf returns an asset's size from its manifest record.
func parseBundle(raw []byte, sizeOf func(uint64) int) (*Bundle, error) {
	if len(raw) < 5 {
		return nil, failf("a bundle is cut short")
	}
	count, offsetSize := int(int32(binary.LittleEndian.Uint32(raw))), int(raw[4])
	step := 8 + offsetSize
	if count < 0 || offsetSize < 1 || offsetSize > 8 || 5+count*step > len(raw) {
		return nil, failf("a bundle is damaged")
	}
	b := &Bundle{assets: make(map[uint64][]byte, count)}
	for k := range count {
		at := 5 + k*step
		guid := binary.LittleEndian.Uint64(raw[at:])
		var offset int
		for i := offsetSize - 1; i >= 0; i-- {
			offset = offset<<8 | int(raw[at+8+i])
		}
		size := sizeOf(guid)
		if offset < 0 || offset > len(raw) || size < 0 || size > len(raw)-offset {
			return nil, failf("asset %016X of a bundle is out of its bytes", guid)
		}
		b.assets[guid] = raw[offset : offset+size]
	}
	return b, nil
}

// Get returns an asset's bytes.
func (b *Bundle) Get(guid uint64) ([]byte, bool) {
	content, ok := b.assets[guid]
	return content, ok
}

// GUIDs returns the bundle's assets in GUID order.
func (b *Bundle) GUIDs() []uint64 {
	out := make([]uint64, 0, len(b.assets))
	for g := range b.assets {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
