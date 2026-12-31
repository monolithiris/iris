// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
)

// The grid as a data pack keeps it (internal/game/datapack, D7): the cells' voxel trees and which cell is which, not the
// chunk. The chunk's other instances and its structured block are left out; the server reads only the cell blobs (their
// 17 table offsets, top masks and tables) and the cell records (key, blob). Many cells share one blob (map 0xC44: 11,608
// cells over 1,075,024 bytes of chunk; the 78 maps of build 104319 with a chunk 0x12 hold 600,666,128 bytes of chunk in all,
// MEASURED).

// packMagic starts a packed grid.
const packMagic = "OW174NAV"

// Version is the version of the packed grid's layout; a file of another version is rebuilt, never read. 2: the path data's CRC,
// the tactical block and the joined visibility follow the cells.
const Version = 2

// The most a packed grid may hold: its blobs' bytes, about eight times the largest chunk of build 104319 (map 0x688's,
// 8,309,312 bytes), and its blobs or cells (map 0xC44 has 11,608 cells). A file over either is refused.
const (
	maxBlobBytes = 64 << 20
	maxRecords   = 1 << 20
)

// Encode is the grid as a data pack keeps it: magic, version, then zlib-compressed u32 blob count, each blob's u32 length
// and bytes, u32 cell count and each cell's u32 key and u32 blob index, then the path data's u64 CRC, the tactical block's u32
// length and bytes (0: none) and the joined visibility (encodeVisibility).
func (g *Grid) Encode() ([]byte, error) {
	var payload bytes.Buffer
	put := func(v uint32) { _ = binary.Write(&payload, binary.LittleEndian, v) }
	put(uint32(len(g.blobs)))
	for _, b := range g.blobs {
		put(uint32(b[1]))
		payload.Write(g.data[b[0] : b[0]+b[1]])
	}
	put(uint32(len(g.cells)))
	for _, c := range g.cells {
		put(c.Key)
		put(uint32(c.blob))
	}
	_ = binary.Write(&payload, binary.LittleEndian, g.crc)
	var visible [][]Seen
	if g.tactical == nil {
		put(0)
	} else {
		put(uint32(len(g.tactical.block)))
		payload.Write(g.tactical.block)
		visible = g.tactical.visible
	}
	payload.Write(encodeVisibility(visible))
	var out bytes.Buffer
	out.WriteString(packMagic)
	_ = binary.Write(&out, binary.LittleEndian, uint32(Version))
	z := zlib.NewWriter(&out)
	if _, err := z.Write(payload.Bytes()); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Decode reads a packed grid (Encode); ErrFormat for one that is not, is of another Version or does not hold together.
func Decode(raw []byte) (*Grid, error) {
	if len(raw) < 12 || string(raw[:8]) != packMagic {
		return nil, fmt.Errorf("%w: not a packed grid", ErrFormat)
	}
	if v := binary.LittleEndian.Uint32(raw[8:]); v != Version {
		return nil, fmt.Errorf("%w: packed grid version %d, this server reads %d", ErrFormat, v, Version)
	}
	z, err := zlib.NewReader(bytes.NewReader(raw[12:]))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	payload, err := io.ReadAll(io.LimitReader(z, 2*maxBlobBytes+32*maxRecords+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	r := reader(payload)
	at := uint64(0)
	next := func() (uint32, bool) {
		if !r.fits(at, 4) {
			return 0, false
		}
		v := r.u32(at)
		at += 4
		return v, true
	}
	count, ok := next()
	if !ok || count > maxRecords {
		return nil, fmt.Errorf("%w: a packed grid's blob count", ErrFormat)
	}
	var data []byte
	blobs := make([][2]int, 0, count)
	for i := uint32(0); i < count; i++ {
		n, ok := next()
		if !ok || !r.fits(at, uint64(n)) || len(data)+int(n) > maxBlobBytes {
			return nil, fmt.Errorf("%w: a packed grid's blob %d", ErrFormat, i)
		}
		blobs = append(blobs, [2]int{len(data), int(n)})
		data = append(data, payload[at:at+uint64(n)]...)
		at += uint64(n)
	}
	cells, ok := next()
	if !ok || cells > maxRecords {
		return nil, fmt.Errorf("%w: a packed grid's cell count", ErrFormat)
	}
	keys := make([][2]uint32, cells)
	for i := range keys {
		key, ok1 := next()
		index, ok2 := next()
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("%w: a packed grid's cell %d", ErrFormat, i)
		}
		keys[i] = [2]uint32{key, index}
	}
	if !r.fits(at, 8) {
		return nil, fmt.Errorf("%w: a packed grid's CRC", ErrFormat)
	}
	crc := r.u64(at)
	at += 8
	size, ok := next()
	if !ok || !r.fits(at, uint64(size)) || size > maxBlobBytes {
		return nil, fmt.Errorf("%w: a packed grid's tactical block", ErrFormat)
	}
	block := append([]byte(nil), payload[at:at+uint64(size)]...)
	at += uint64(size)
	visible, ok := decodeVisibility(r, &at)
	if !ok {
		return nil, fmt.Errorf("%w: a packed grid's visibility", ErrFormat)
	}
	if at != uint64(len(payload)) {
		return nil, fmt.Errorf("%w: %d bytes left after a packed grid's visibility", ErrFormat, uint64(len(payload))-at)
	}
	g, err := build(data, blobs, keys)
	if err != nil {
		return nil, err
	}
	g.crc = crc
	if size > 0 {
		if g.tactical, err = readTactical(block); err != nil {
			return nil, err
		}
		if visible != nil && len(visible) != g.tactical.n {
			return nil, fmt.Errorf("%w: a packed grid's visibility lists %d volumes of %d", ErrFormat, len(visible), g.tactical.n)
		}
		g.tactical.visible = visible
	}
	return g, nil
}
