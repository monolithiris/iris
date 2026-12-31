// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Read-only resource graph (TRG) parser for resolving bundled asset indices.

package casc

import (
	"bytes"
	"encoding/binary"
)

type resourceGraph struct {
	name  string
	build uint32
	types *bundleIndex
}

const (
	graphHeader  = 64
	encryptedTRG = 0x677274
)

// parseResourceGraph decrypts and reads the bundle index of a local resource graph.
func parseResourceGraph(raw []byte, name string, build uint32) (*resourceGraph, error) {
	if len(raw) < graphHeader {
		return nil, failf("%s is cut short", name)
	}
	u32 := func(at int) int { return int(binary.LittleEndian.Uint32(raw[at:])) }
	if uint32(u32(60))>>8 != encryptedTRG {
		return nil, failf("%s is not an encrypted resource graph", name)
	}
	header := cryptoHeader{build: uint32(u32(4)), count: int32(u32(24))}
	key, iv, err := manifestKeys("trg", build, header, name)
	if err != nil {
		return nil, err
	}
	body, err := decryptBlocks(raw[graphHeader:], key, iv)
	if err != nil {
		return nil, err
	}
	sizes := []int{u32(28), u32(36), u32(56), u32(44)}
	at := 0
	var blocks [][]byte
	for _, size := range sizes {
		if size < 0 || at+size > len(body) {
			return nil, failf("%s: its blocks do not fit", name)
		}
		blocks = append(blocks, body[at:at+size])
		at += size
	}
	pad := len(body) - at
	if pad < 1 || pad > 16 || !bytes.Equal(body[at:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return nil, failf("%s does not decrypt", name)
	}
	types, err := parseBundleIndex(blocks[3])
	if err != nil {
		return nil, err
	}
	return &resourceGraph{name: name, build: build, types: types}, nil
}
