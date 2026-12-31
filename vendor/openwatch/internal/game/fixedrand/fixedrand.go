// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package fixedrand is the client's two fixed random tables: 16,384 32-bit numbers (Table) and 16,384 floats (Floats) the
// client fills at start-up from generators seeded with constants, so every client and the server read the same number at
// an index. It is a port of the client, generated here, not read from the image: the tables lie in the zero-filled
// end of the image's data, which the files do not hold.
//
// CODE: the start-up init calls the fill with the table and the seed
// . The fill seeds the thread's random pool, an SFMT19937 (the generator of the public
// SFMT source with its standard parameter set: the masks at and the parity words are the
// source's), through its +0x18, and takes 16,384 words, each the pool's word at --count
// , refilling the whole state through +0x20 when the count is 0: each block of 624 is read from
// its last word down to its first.
package fixedrand

import (
	"sync"

	"openwatch/internal/game/clientconst"
)

// Size is the number of the table's words; an index is taken modulo it (and 0x3FFF in its readers).
const Size = 1 << 14

// SFMT19937's parameters, as the public source's SFMT-params19937.h gives them; the client's masks and parity words are these.
const (
	sfmtN    = 156 // 128-bit words of the state
	sfmtN32  = sfmtN * 4
	sfmtPos1 = 122
	sfmtSL1  = 18
	sfmtSL2  = 1 // bytes
	sfmtSR1  = 11
	sfmtSR2  = 1 // bytes
)

var (
	sfmtMask   = [4]uint32{0xdfffffef, 0xddfecb7f, 0xbffaffff, 0xbffffff6}
	sfmtParity = [4]uint32{0x00000001, 0x00000000, 0x00000000, 0x13c9e684}
)

// Table is the filled table, made on first use; its readers are the client's (Word, Int here, the spread models' in
// package combat).
var Table = sync.OnceValue(func() *[Size]uint32 {
	return fill(uint32(clientconst.Default().Word("fixedrand.seed")))
})

// Word is the table's word at an index.
func Word(index int) uint32 { return Table()[index&(Size-1)] }

// Int is STUConfigVarGetFixedRNGInt's value for an index and two bounds: the bounds are sorted (signed) into a least and a
// most, the most is included, and the reader takes the word at the index modulo the count of values (unsigned) plus the
// least. CODE: the evaluator evaluates its children at +0x10 (the
// index), +0x18 and +0x20 (the bounds), sorts the bounds with a signed compare, adds 1 to the most
// and calls the reader with the table, the index, the least and the most plus one. The reader takes n = high -
// low and answers word + low when n is 0xFFFFFFFF, else word mod n plus low, in
// 32 bits. A count of 0 (the bounds the whole 32-bit range) faults the client's divide; here it answers word + low.
func Int(index, a, b int32) int32 { return Range(Word(int(index)), a, b) }

// Range is Int for a word given (one a replay pinned: what the table holds at its index).
func Range(v uint32, a, b int32) int32 {
	low, high := a, b
	if low > high {
		low, high = high, low
	}
	n := uint32(high) + 1 - uint32(low)
	if n == 0xFFFFFFFF || n == 0 {
		return int32(v + uint32(low))
	}
	return int32(v%n + uint32(low))
}

// fill is the client's fill: the generator seeded, and Size words taken from the end of each block.
func fill(seed uint32) *[Size]uint32 {
	var out [Size]uint32
	var g sfmt
	g.seed(seed)
	count := 0
	for i := range out {
		if count == 0 {
			g.generate()
			count = sfmtN32
		}
		count--
		out[i] = g.state[count]
	}
	return &out
}

// sfmt is the SFMT19937 state, as 32-bit words, four to a 128-bit word, the least significant first.
type sfmt struct{ state [sfmtN32]uint32 }

// seed is sfmt_init_gen_rand: the state from the seed by the linear recurrence, then the period certified by the parity.
func (g *sfmt) seed(seed uint32) {
	s := &g.state
	s[0] = seed
	for i := 1; i < sfmtN32; i++ {
		s[i] = 1812433253*(s[i-1]^(s[i-1]>>30)) + uint32(i)
	}
	inner := uint32(0)
	for i := range 4 {
		inner ^= s[i] & sfmtParity[i]
	}
	for i := 16; i > 0; i >>= 1 {
		inner ^= inner >> i
	}
	if inner&1 == 1 {
		return
	}
	for i := range 4 {
		for work := uint32(1); work != 0; work <<= 1 {
			if work&sfmtParity[i] != 0 {
				s[i] ^= work
				return
			}
		}
	}
}

// word128 is the state's 128-bit word i as its low and high halves.
func (g *sfmt) word128(i int) (lo, hi uint64) {
	s := g.state[4*i : 4*i+4]
	return uint64(s[0]) | uint64(s[1])<<32, uint64(s[2]) | uint64(s[3])<<32
}

func (g *sfmt) put128(i int, lo, hi uint64) {
	s := g.state[4*i : 4*i+4]
	s[0], s[1], s[2], s[3] = uint32(lo), uint32(lo>>32), uint32(hi), uint32(hi>>32)
}

// generate is sfmt_gen_rand_all: every 128-bit word of the state made again by the recursion.
func (g *sfmt) generate() {
	r1lo, r1hi := g.word128(sfmtN - 2)
	r2lo, r2hi := g.word128(sfmtN - 1)
	for i := range sfmtN {
		b := i + sfmtPos1
		if b >= sfmtN {
			b -= sfmtN
		}
		alo, ahi := g.word128(i)
		blo, bhi := g.word128(b)
		lo, hi := recursion(alo, ahi, blo, bhi, r1lo, r1hi, r2lo, r2hi)
		g.put128(i, lo, hi)
		r1lo, r1hi = r2lo, r2hi
		r2lo, r2hi = lo, hi
	}
}

// recursion is do_recursion: a ^ (a << SL2 bytes) ^ ((b >> SR1) & MSK) ^ (c >> SR2 bytes) ^ (d << SL1), the byte shifts of
// the whole 128 bits, the bit shifts of each 32-bit word.
func recursion(alo, ahi, blo, bhi, clo, chi, dlo, dhi uint64) (lo, hi uint64) {
	const sl, sr = sfmtSL2 * 8, sfmtSR2 * 8
	xlo, xhi := alo<<sl, ahi<<sl|alo>>(64-sl)
	ylo, yhi := clo>>sr|chi<<(64-sr), chi>>sr
	masked := func(v uint64, m0, m1 uint32) uint64 {
		return uint64(uint32(v)>>sfmtSR1&m0) | uint64(uint32(v>>32)>>sfmtSR1&m1)<<32
	}
	left := func(v uint64) uint64 { return uint64(uint32(v)<<sfmtSL1) | uint64(uint32(v>>32)<<sfmtSL1)<<32 }
	lo = alo ^ xlo ^ masked(blo, sfmtMask[0], sfmtMask[1]) ^ ylo ^ left(dlo)
	hi = ahi ^ xhi ^ masked(bhi, sfmtMask[2], sfmtMask[3]) ^ yhi ^ left(dhi)
	return lo, hi
}

// floatSeed is the state of the float table's generator before its fill: the qword at holds in
// the client's static image; a memory dump holds it after the fill,
// 0x8A462DA4D0E569C9, which the fill below ends on.
const floatSeed = 0x3AF714A

// Floats is the client's second fixed table: 16,384 floats at, filled at start-up by (from the same
// init) in increasing order. Each entry is three steps of a xorshift64 (shifts 13 left, 17 right, 5 left,
// ), each step giving (int64)(new + old) * 2^-63 as a double, the three
// summed in double and rounded to a float. Its reader is the spread pattern's sampler (a radius, when the
// pattern's byte +0x50 is set) through; the server's spread does not read it yet (KNOWN-GAPS).
var Floats = sync.OnceValue(func() *[Size]float32 {
	var out [Size]float32
	s := uint64(floatSeed)
	for i := range out {
		sum := 0.0
		for range 3 {
			n := s ^ s<<13
			n ^= n >> 17
			n ^= n << 5
			sum += float64(int64(n+s)) * 0x1p-63
			s = n
		}
		out[i] = float32(sum)
	}
	return &out
})
