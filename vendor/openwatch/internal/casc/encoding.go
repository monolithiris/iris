// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Read-only encoding table mapping content keys (MD5) to encoding keys in local CASC archives.

package casc

import (
	"bytes"
	"encoding/binary"
)

type encodingTable struct {
	cpage, epage int
	cindex       [][]byte
	cpages       [][]byte
}

// encodingEntry is one file record in the encoding table.
type encodingEntry struct {
	ckey, ekey [16]byte
	size       int
}

const (
	encodingHeader = 22
	encodingMagic  = "EN"
	contentEntry   = 22
	pageIndexRow   = 32
)

// parseEncoding reads an encoding table.
func parseEncoding(raw []byte) (*encodingTable, error) {
	if len(raw) < encodingHeader || string(raw[:2]) != encodingMagic || raw[2] != 1 || raw[3] != 16 || raw[4] != 16 || raw[17] != 0 {
		return nil, failf("not an encoding table")
	}
	e := &encodingTable{
		cpage: int(binary.BigEndian.Uint16(raw[5:])) * 1024,
		epage: int(binary.BigEndian.Uint16(raw[7:])) * 1024,
	}
	ccount, ecount := int(binary.BigEndian.Uint32(raw[9:])), int(binary.BigEndian.Uint32(raw[13:]))
	especSize := int(binary.BigEndian.Uint32(raw[18:]))
	at := encodingHeader
	take := func(n int) []byte {
		if n < 0 || n > len(raw)-at {
			return nil
		}
		b := raw[at : at+n]
		at += n
		return b
	}
	if take(especSize) == nil && especSize > 0 {
		return nil, failf("the encoding table's especs are cut short")
	}
	if ccount < 0 || e.cpage <= 0 || ccount > (len(raw)-at)/pageIndexRow {
		return nil, failf("the encoding table's %d content index entries are cut short", ccount)
	}
	for range ccount {
		e.cindex = append(e.cindex, take(pageIndexRow))
	}
	if ccount > (len(raw)-at)/e.cpage {
		return nil, failf("the encoding table's %d content pages are cut short", ccount)
	}
	for range ccount {
		e.cpages = append(e.cpages, take(e.cpage))
	}
	// Validate encoding page bounds remain within raw even though read-only lookup only uses content pages.
	if ecount < 0 || e.epage <= 0 || ecount > (len(raw)-at)/(pageIndexRow+e.epage) {
		return nil, failf("the encoding table's %d encoding pages are cut short", ecount)
	}
	return e, nil
}

// pageFor is the page whose first key is the last one not above key.
func pageFor(index [][]byte, key []byte) int {
	i := 0
	for j, row := range index {
		if bytes.Compare(row[:16], key) <= 0 {
			i = j
		}
	}
	return i
}

func pageEntries(page []byte) [][]byte {
	var out [][]byte
	for pos := 0; pos+contentEntry <= len(page) && page[pos] != 0; {
		size := contentEntry + 16*int(page[pos])
		if pos+size > len(page) {
			break
		}
		out = append(out, page[pos:pos+size])
		pos += size
	}
	return out
}

func uint40(b []byte) int { return int(b[0])<<32 | int(binary.BigEndian.Uint32(b[1:])) }

// lookup returns the encoding entry for a content key.
func (e *encodingTable) lookup(ckey [16]byte) (encodingEntry, bool) {
	if len(e.cpages) == 0 {
		return encodingEntry{}, false
	}
	for _, entry := range pageEntries(e.cpages[pageFor(e.cindex, ckey[:])]) {
		if bytes.Equal(entry[6:22], ckey[:]) {
			return encodingEntry{ckey: ckey, ekey: [16]byte(entry[22:38]), size: uint40(entry[1:6])}, true
		}
	}
	return encodingEntry{}, false
}
