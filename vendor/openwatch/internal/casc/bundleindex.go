// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Read-only type bundle index parsed from the local resource graph.

package casc

import "encoding/binary"

type bundleIndex struct {
	sections []indexSection
}

type indexSection struct {
	typ     uint16
	bundles []indexedBundle
}

type indexedBundle struct {
	guid   uint64
	assets []uint64
}

// parseBundleIndex reads a type bundle index.
func parseBundleIndex(raw []byte) (*bundleIndex, error) {
	x := &bundleIndex{}
	for pos := 0; pos < len(raw); {
		if pos+16 > len(raw) || binary.LittleEndian.Uint64(raw[pos:]) != 0x10 {
			return nil, failf("the type bundle index is damaged at %X", pos)
		}
		size := int(binary.LittleEndian.Uint32(raw[pos+8:]))
		count := int(binary.LittleEndian.Uint16(raw[pos+12:]))
		if size < 16+40*count || pos+size > len(raw) {
			return nil, failf("the type bundle index is damaged at %X", pos)
		}
		s := indexSection{typ: binary.LittleEndian.Uint16(raw[pos+14:])}
		sec := raw[pos : pos+size]
		for k := range count {
			d := sec[16+40*k:]
			at, assetsAt, marksAt := int(binary.LittleEndian.Uint64(d)), int(binary.LittleEndian.Uint64(d[8:])), int(binary.LittleEndian.Uint64(d[16:]))
			n := int(binary.LittleEndian.Uint32(d[32:]))
			if at < 0 || at > size-8 || assetsAt < 0 || assetsAt > size || n > (size-assetsAt)/8 ||
				marksAt < 0 || marksAt > size || n > (size-marksAt)/2 {
				return nil, failf("the type bundle index is damaged at %X", pos)
			}
			b := indexedBundle{guid: binary.LittleEndian.Uint64(sec[at:]), assets: make([]uint64, 0, n)}
			for i := range n {
				b.assets = append(b.assets, binary.LittleEndian.Uint64(sec[assetsAt+8*i:]))
			}
			s.bundles = append(s.bundles, b)
		}
		x.sections = append(x.sections, s)
		pos += size
	}
	return x, nil
}

func (x *bundleIndex) section(typ uint16) *indexSection {
	for i := range x.sections {
		if x.sections[i].typ == typ {
			return &x.sections[i]
		}
	}
	return nil
}
