// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Read-only local index reader for data\casc\data\XXVVVVVVVV.idx.

package casc

import (
	"encoding/binary"
	"os"
)

type indexFile struct {
	path    string
	entries [][]byte
}

// place is where a file is in the archives: its archive number, its offset there and its size with the 30-byte
// entry header.
type place struct {
	archive, offset, size int
}

const (
	indexSizeBytes   = 4
	indexOffsetBytes = 5
	indexOffsetBits  = 30
)

// readIndexFile reads a local index file without modifying it.
func readIndexFile(path string) (*indexFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) < 8 {
		return nil, failf("index %s has %d bytes", path, len(raw))
	}
	headerSize := int(binary.LittleEndian.Uint32(raw))
	if headerSize < 8 || headerSize > len(raw)-8 {
		return nil, failf("index %s has a header of %d bytes", path, headerSize)
	}
	header := raw[8 : 8+headerSize]
	if binary.LittleEndian.Uint16(header) != indexVersion || header[3] != 0 || header[4] != indexSizeBytes ||
		header[5] != indexOffsetBytes || header[6] != keySize || header[7] != indexOffsetBits {
		return nil, failf("index %s has an unknown layout %x", path, header[:8])
	}
	entriesAt := (8 + headerSize + 15) &^ 15
	if entriesAt+8 > len(raw) {
		return nil, failf("index %s has no entries block", path)
	}
	count := int(binary.LittleEndian.Uint32(raw[entriesAt:])) / entrySize
	at := entriesAt + 8
	if count > (len(raw)-at)/entrySize {
		return nil, failf("index %s lists %d entries past its %d bytes", path, count, len(raw))
	}
	x := &indexFile{path: path, entries: make([][]byte, 0, count)}
	for k := range count {
		x.entries = append(x.entries, append([]byte(nil), raw[at+k*entrySize:at+(k+1)*entrySize]...))
	}
	return x, nil
}

// entryPlace is the place an index entry gives.
func entryPlace(entry []byte) place {
	low := binary.BigEndian.Uint32(entry[10:])
	return place{int(entry[9])<<2 | int(low>>indexOffsetBits), int(low & (1<<indexOffsetBits - 1)),
		int(binary.LittleEndian.Uint32(entry[14:]))}
}
