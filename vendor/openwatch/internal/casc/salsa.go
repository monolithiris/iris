// SPDX-FileCopyrightText: Copyright (c) 2020 overtools
// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: MIT AND LicenseRef-OpenWatch-Snapshot-1.0

// Salsa20/20 decodes encrypted BLTE payloads. A 64-byte block is made from
// sixteen little-endian words: constants at 0/5/10/15, key at 1-4/11-14,
// nonce at 6/7 and a 64-bit block counter at 8/9. Arithmetic wraps at 32 bits.

package casc

import (
	"encoding/binary"
	"math/bits"
)

func salsaQuarter(x *[16]uint32, a, b, c, d int) {
	x[b] ^= bits.RotateLeft32(x[a]+x[d], 7)
	x[c] ^= bits.RotateLeft32(x[b]+x[a], 9)
	x[d] ^= bits.RotateLeft32(x[c]+x[b], 13)
	x[a] ^= bits.RotateLeft32(x[d]+x[c], 18)
}

func salsa20(raw, key []byte, nonce [8]byte) ([]byte, error) {
	if len(key) != 16 && len(key) != 32 {
		return nil, failf("salsa20 key has %d bytes", len(key))
	}
	constants := []byte("expand 16-byte k")
	if len(key) == 32 {
		constants = []byte("expand 32-byte k")
	}
	var state [16]uint32
	for i := range 4 {
		state[i*5] = binary.LittleEndian.Uint32(constants[i*4:])
		state[1+i] = binary.LittleEndian.Uint32(key[i*4:])
		state[11+i] = binary.LittleEndian.Uint32(key[len(key)-16+i*4:])
	}
	state[6], state[7] = binary.LittleEndian.Uint32(nonce[:]), binary.LittleEndian.Uint32(nonce[4:])
	out := make([]byte, len(raw))
	for at := 0; at < len(raw); at += 64 {
		x := state
		for round := 0; round < 20; round += 2 {
			salsaQuarter(&x, 0, 4, 8, 12)
			salsaQuarter(&x, 5, 9, 13, 1)
			salsaQuarter(&x, 10, 14, 2, 6)
			salsaQuarter(&x, 15, 3, 7, 11)
			salsaQuarter(&x, 0, 1, 2, 3)
			salsaQuarter(&x, 5, 6, 7, 4)
			salsaQuarter(&x, 10, 11, 8, 9)
			salsaQuarter(&x, 15, 12, 13, 14)
		}
		var stream [64]byte
		for i := range x {
			binary.LittleEndian.PutUint32(stream[i*4:], x[i]+state[i])
		}
		for i := range min(64, len(raw)-at) {
			out[at+i] = raw[at+i] ^ stream[i]
		}
		state[8]++
		if state[8] == 0 {
			state[9]++
		}
	}
	return out, nil
}
