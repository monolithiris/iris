// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package jamcipher is the PANAMA stream cipher that encrypts the JAM lobby connection.
//
// PANAMA keeps a state of 17 words and a buffer of 32 stages of 8 words. Each step runs one round on the
// state (gamma, pi, theta, sigma) and feeds 8 words into the buffer. Key setup pushes the 8 key words twice
// and then runs 32 blank steps. After that, every blank step gives 32 bytes of keystream.
//
// The state words are stored in a different order than in the PANAMA paper, so the index tables below do
// not match the paper's. Buffer stages are picked relative to a counter that grows by 0x20 per step.
package jamcipher

import (
	"encoding/binary"
	"errors"
	"math/bits"
)

const (
	// KeySize is the length of the key in bytes.
	KeySize = 32
	// blockSize is the bytes of keystream one blank step gives.
	blockSize = 32
)

// ErrKeySize is returned for a key that is not KeySize bytes long.
var ErrKeySize = errors.New("jamcipher: the key must be 32 bytes")

// gammaInputs: new word i is (^a[x] | a[y]) ^ a[z] for the (x, y, z) at position i.
var gammaInputs = [17][3]int{
	{4, 8, 12}, {5, 9, 13}, {6, 10, 14}, {7, 11, 15},
	{0, 4, 8}, {1, 5, 9}, {2, 6, 10}, {3, 7, 11},
	{13, 0, 4}, {14, 1, 5}, {15, 2, 6}, {16, 3, 7},
	{9, 13, 0}, {10, 14, 1}, {11, 15, 2}, {12, 16, 3},
	{8, 12, 16},
}

// piOutput: where each of the first 16 gamma words lands, and by how many bits it is rotated left.
// Word 16 stays.
var piOutput = [16][2]int{
	{13, 15}, {1, 4}, {6, 2}, {11, 9},
	{10, 23}, {15, 27}, {3, 8}, {8, 3},
	{7, 24}, {12, 1}, {0, 10}, {5, 28},
	{4, 6}, {9, 21}, {14, 13}, {2, 14},
}

// Buffer feed: input word i is XORed into slot nearSlots[i] of the next stage, and the old value of that
// slot is XORed into slot farSlots[i] of the stage eight ahead.
var (
	nearSlots = [8]int{0, 2, 4, 6, 1, 3, 5, 7}
	farSlots  = [8]int{5, 7, 0, 2, 4, 6, 1, 3}
)

// keystreamWords are the state words that make up one 32-byte keystream block, in output order.
var keystreamWords = [8]int{14, 10, 6, 2, 15, 11, 7, 3}

type (
	state [17]uint32
	stage [8]uint32
)

// Stage offsets from the counter, as 32-bit values (the negative ones wrap).
const (
	offNear     = 0x20
	offFar      = 0x100
	offBehind   = 0xFFFFFE00 // -0x200
	offBehindIn = 0xFFFFFF80 // -0x80
	offAhead    = 0x200
)

// Cipher is one direction of a JAM connection. The same call encrypts and decrypts.
type Cipher struct {
	a       state
	buffer  [32]stage
	counter uint32
	block   [blockSize]byte
	pos     int // bytes of block used; blockSize means a new block is needed
}

// New sets up the cipher for key.
func New(key []byte) (*Cipher, error) {
	if len(key) != KeySize {
		return nil, ErrKeySize
	}
	c := &Cipher{counter: 1, pos: blockSize}
	var words stage
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(key[4*i:])
	}
	for range 2 {
		c.push(words)
	}
	for range 32 {
		c.pull()
	}
	return c, nil
}

func (c *Cipher) stage(offset uint32) *stage {
	return &c.buffer[((c.counter+offset)&0x3E0)>>5]
}

func (c *Cipher) feedBuffer(words stage) {
	near := c.stage(offNear)
	far := c.stage(offFar)
	for i, word := range words {
		old := near[nearSlots[i]]
		near[nearSlots[i]] = old ^ word
		far[farSlots[i]] ^= old
	}
}

// push is a step that absorbs 8 input words (used for the key).
func (c *Cipher) push(words stage) {
	c.feedBuffer(words)
	inject := stage{words[0], words[4], words[1], words[5], words[2], words[6], words[3], words[7]}
	c.a = round(c.a, inject, *c.stage(offBehind))
	c.counter += 0x20
}

// pull is a blank step: the buffer is fed from the state, and sigma mixes in an older stage.
func (c *Cipher) pull() {
	a := c.a
	c.feedBuffer(stage{a[12], a[8], a[4], a[0], a[13], a[9], a[5], a[1]})
	c.a = round(a, *c.stage(offBehindIn), *c.stage(offAhead))
	c.counter += 0x20
}

func (c *Cipher) nextBlock() {
	for i, w := range keystreamWords {
		binary.LittleEndian.PutUint32(c.block[4*i:], c.a[w])
	}
	c.pull()
	c.pos = 0
}

// Crypt encrypts or decrypts data in place and returns it.
func (c *Cipher) Crypt(data []byte) []byte {
	for i := range data {
		if c.pos >= len(c.block) {
			c.nextBlock()
		}
		data[i] ^= c.block[c.pos]
		c.pos++
	}
	return data
}

// round is one round on the 17-word state. inject and st are the 8 words that sigma mixes in.
func round(a state, inject, st stage) state {
	var gamma state
	for i, in := range gammaInputs {
		gamma[i] = (^a[in[0]] | a[in[1]]) ^ a[in[2]]
	}

	var pi state
	for i := range piOutput {
		pi[piOutput[i][0]] = bits.RotateLeft32(gamma[i], piOutput[i][1])
	}
	pi[16] = gamma[16]

	var theta state
	for i := range theta {
		theta[i] = pi[i] ^ pi[(i+1)%17] ^ pi[(i+13)%17] // (i - 4) mod 17
	}

	theta[16] ^= 1
	for group, pair := range [4]int{3, 2, 1, 0} {
		first := 4 * group
		theta[first] ^= inject[2*pair]
		theta[first+1] ^= inject[2*pair+1]
		theta[first+2] ^= st[2*pair]
		theta[first+3] ^= st[2*pair+1]
	}
	return theta
}
