// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Read-only content manifest (CMF): the assets of the root or of one language, by GUID. Numbers little endian.

package casc

import (
	"encoding/binary"
	"sort"
)

// Manifest is a content manifest opened read-only.
type Manifest struct {
	build   uint32
	name    string
	header  cryptoHeader
	entries []byte
	records []record
}

// record is one asset of a manifest.
type record struct {
	guid  uint64
	size  uint32
	flags uint8
	ckey  [16]byte
}

const (
	bundled        = 0x80
	manifestHeader = 48
	manifestEntry  = 20
	manifestRecord = 29
	encryptedCMF   = 0x636D66
)

// parseManifest decrypts and reads a content manifest stored under that file name, in an install of that build.
func parseManifest(raw []byte, name string, build uint32) (*Manifest, error) {
	if len(raw) < manifestHeader {
		return nil, failf("%s has %d bytes", name, len(raw))
	}
	if binary.LittleEndian.Uint32(raw[44:])>>8 != encryptedCMF {
		return nil, failf("%s is not an encrypted content manifest", name)
	}
	m := &Manifest{name: name, build: build, header: cryptoHeader{
		build: binary.LittleEndian.Uint32(raw), count: int32(binary.LittleEndian.Uint32(raw[32:]))}}
	key, iv, err := manifestKeys("cmf", build, m.header, name)
	if err != nil {
		return nil, err
	}
	body, err := decryptBlocks(raw[manifestHeader:], key, iv)
	if err != nil {
		return nil, err
	}
	entries, data := int(int32(binary.LittleEndian.Uint32(raw[40:]))), int(m.header.count)
	if entries < 0 || data < 0 || entries > len(body)/manifestEntry || data > (len(body)-entries*manifestEntry)/manifestRecord {
		return nil, failf("%s: %d entries and %d records do not fit", name, entries, data)
	}
	m.entries = body[:entries*manifestEntry]
	if entries > 0 && binary.LittleEndian.Uint32(m.entries) != 1 {
		return nil, failf("%s does not decrypt", name)
	}
	for k := range data {
		at := len(m.entries) + k*manifestRecord
		m.records = append(m.records, record{guid: binary.LittleEndian.Uint64(body[at:]),
			size: binary.LittleEndian.Uint32(body[at+8:]), flags: body[at+12], ckey: [16]byte(body[at+13 : at+29])})
	}
	for k := 1; k < len(m.records); k++ {
		if m.records[k-1].guid >= m.records[k].guid {
			return nil, failf("%s does not decrypt: records %d and %d are out of GUID order", name, k-1, k)
		}
	}
	return m, nil
}

func (m *Manifest) search(guid uint64) int {
	return sort.Search(len(m.records), func(i int) bool { return m.records[i].guid >= guid })
}

// Assets are the GUIDs of one asset type the manifest holds as files of their own (not in bundles), in GUID order.
func (m *Manifest) Assets(typ uint16) []uint64 {
	var out []uint64
	for _, r := range m.records {
		if AssetType(r.guid) == typ && r.flags&bundled == 0 {
			out = append(out, r.guid)
		}
	}
	return out
}

// All are the GUIDs of every asset the manifest holds as a file of its own (not in a bundle), in GUID order.
func (m *Manifest) All() []uint64 {
	var out []uint64
	for _, r := range m.records {
		if r.flags&bundled == 0 {
			out = append(out, r.guid)
		}
	}
	return out
}

// ContentKey is the content key of an asset that has a file of its own; false when the manifest does not have the asset or it
// lives in a bundle.
func (m *Manifest) ContentKey(guid uint64) ([16]byte, bool) {
	r, ok := m.find(guid)
	if !ok || r.flags&bundled != 0 {
		return [16]byte{}, false
	}
	return r.ckey, true
}

func (m *Manifest) find(guid uint64) (record, bool) {
	if i := m.search(guid); i < len(m.records) && m.records[i].guid == guid {
		return m.records[i], true
	}
	return record{}, false
}
