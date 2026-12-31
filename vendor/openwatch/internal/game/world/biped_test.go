// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package world

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"

	"openwatch/internal/bits"
)

// readBlock reads a record's animation state as the client does (: a presence bit, the reference's 256 bytes, a changed
// bit, then: a bit per 64 bytes, per 16: a bit, a bit per word, a bit and 8 bits per byte). It gives the bytes
// and the offsets the record marked.
func readBlock(t *testing.T, r *bits.Reader, reference [0x100]byte) (block [0x100]byte, marked []int) {
	t.Helper()
	if !r.Bit() {
		t.Fatal("no animation state")
	}
	block = reference
	if !r.Bit() {
		return block, nil
	}
	for group := 0; group < 0x100; group += 0x40 {
		if !r.Bit() {
			continue
		}
		for run := group; run < group+0x40; run += 0x10 {
			if !r.Bit() {
				continue
			}
			for word := run; word < run+0x10; word += 4 {
				if !r.Bit() {
					continue
				}
				for k := word; k < word+4; k++ {
					if r.Bit() {
						block[k] = byte(r.Bits(8))
						marked = append(marked, k)
					}
				}
			}
		}
	}
	return block, marked
}

// clientBiped is what the client's biped updater takes from the block in its rewind.
type clientBiped struct {
	header               uint32
	overrides            bool
	character            bool // any byte of the character block set
	flags                byte
	aimA, aimB           float32 // bytes 99, 100 (snorm8)
	category, held       uint16
	heldTurn             float32
	u106, phaseA, phaseB float32
	turnSpring           float32
	turn                 float32
	clamp                float32
	subFlags             byte
	subTicks             [2]uint32
}

// unorm and snorm are the client's byte readers and, in its float32 arithmetic.
func unorm(b byte) float32 { return float32(float32(b)-128)*float32(0.003937007859349251) + 0.5 }
func snorm(b byte) float32 { return float32(float32(b)-128) * float32(1.0/127) }

func parseBiped(b [0x100]byte) clientBiped {
	c := clientBiped{header: binary.LittleEndian.Uint32(b[0:]), overrides: b[4]&1 != 0}
	for _, v := range b[5:98] {
		c.character = c.character || v != 0
	}
	c.flags = b[98]
	c.aimA, c.aimB = snorm(b[99]), snorm(b[100])
	c.category, c.held = binary.LittleEndian.Uint16(b[101:]), binary.LittleEndian.Uint16(b[103:])
	c.heldTurn = snorm(b[105])
	c.u106, c.phaseA, c.phaseB, c.turnSpring = unorm(b[106]), unorm(b[107]), unorm(b[108]), unorm(b[109])
	c.turn, c.clamp = snorm(b[110]), unorm(b[111])
	at := 112 // b5 (the optional vector) is clear: the sub-state follows
	c.subFlags = b[at]
	c.subTicks = [2]uint32{binary.LittleEndian.Uint32(b[at+1:]), binary.LittleEndian.Uint32(b[at+5:])}
	return c
}

// A full record carries a walking body's biped block as the client's rewind reads it: the header word set, no overrides, the character
// block all zeros, the reset defaults of 's fields (b4 set, the turn spring 1, the rest 0), the stride phase in both trackers and
// the category and the input sub-state as given.
func TestAFullRecordsBipedBlockReadsAsTheClientsUpdater(t *testing.T) {
	pose := BipedPose{Present: true, Phase: 0.37, Category: 0x15, Stopping: true, Input: true, Ground: true, Ticks: [2]uint32{1200, 950}}
	state := Movement{Biped: pose}
	w := &bits.Writer{}
	animPart(w, &state, nil)
	data, err := w.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	block, _ := readBlock(t, bits.NewReader(data), [0x100]byte{})
	c := parseBiped(block)
	want := clientBiped{header: 1, flags: 0x10 | 0x04, category: 0x15, subFlags: 3, subTicks: [2]uint32{1200, 950}, turnSpring: 1}
	if c.header != want.header || c.overrides || c.character || c.flags != want.flags || c.category != want.category || c.held != 0 ||
		c.subFlags != want.subFlags || c.subTicks != want.subTicks {
		t.Fatalf("the client reads %+v", c)
	}
	for name, v := range map[string]float32{"aimA": c.aimA, "aimB": c.aimB, "heldTurn": c.heldTurn, "u106": c.u106, "turn": c.turn, "clamp": c.clamp} {
		if math.Abs(float64(v)) > 0.004 {
			t.Errorf("%s reads %v, want 0", name, v)
		}
	}
	if c.turnSpring != 1 {
		t.Errorf("the turn spring reads %v, want 1", c.turnSpring)
	}
	if c.phaseA != c.phaseB || c.phaseA != StridePhase(0.37) || math.Abs(float64(c.phaseA)-0.37) > 1.0/254 {
		t.Errorf("the phases read %v %v, want %v", c.phaseA, c.phaseB, StridePhase(0.37))
	}
}

// A walking body's record against its last one marks only the two stride phase bytes: every other byte of the block is the reference's.
func TestABipedRecordAgainstItsLastMarksOnlyTheStridePhase(t *testing.T) {
	base := Movement{Biped: BipedPose{Present: true, Phase: 0.30, Category: 0x15, Stopping: true, Input: true, Ground: true, Ticks: [2]uint32{90, 40}}}
	state := base
	state.Biped.Phase = 0.33
	if !GoesAgainst(&state, &base) {
		t.Fatal("a biped state does not go against another")
	}
	w := &bits.Writer{}
	animPart(w, &state, &base)
	data, err := w.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	block, marked := readBlock(t, bits.NewReader(data), base.Biped.Block())
	if !slices.Equal(marked, []int{107, 108}) {
		t.Errorf("the record marks bytes %v, want [107 108]", marked)
	}
	if block != state.Biped.Block() {
		t.Error("the client's block is not the state's")
	}
	if w.Len() > 48 {
		t.Errorf("the walking record's block takes %d bits", w.Len())
	}
	same := &bits.Writer{}
	animPart(same, &base, &base)
	if same.Len() != 2 {
		t.Errorf("an unchanged block takes %d bits, want 2 (present, not changed)", same.Len())
	}
}

// A body that gains or loses its block goes whole: the reference's bytes the client has would not be the block's.
func TestABipedStateGoesWholeAgainstOneWithoutTheBlock(t *testing.T) {
	plain := Movement{}
	posed := Movement{Biped: BipedPose{Present: true}}
	if !PlainMovement(&posed) {
		t.Fatal("a biped state is not plain")
	}
	if GoesAgainst(&posed, &plain) || GoesAgainst(&plain, &posed) {
		t.Error("a state with the block goes against one without")
	}
}

// StridePhase is the phase as the client decodes the byte the record carries: within half a step of it,
// and the same for its own result.
func TestStridePhaseIsTheClientsDecodedByte(t *testing.T) {
	for _, p := range []float64{0, 0.001, 0.25, 0.5, 0.731, 0.999} {
		q := StridePhase(p)
		if math.Abs(float64(q)-p) > 0.5/254+1e-6 || StridePhase(float64(q)) != q {
			t.Errorf("phase %v decodes as %v", p, q)
		}
	}
}

// TestMaskBytesWritesWhatTheClosureFormWrote: the 256-bit mask writes the same bits as the form that asked a function per byte at
// every level (before 2026-11-24), for masks empty, full and random.
func TestMaskBytesWritesWhatTheClosureFormWrote(t *testing.T) {
	old := func(out *bits.Writer, marked func(k int) (byte, bool)) {
		has := func(from, to int) bool {
			for k := from; k < to; k++ {
				if _, ok := marked(k); ok {
					return true
				}
			}
			return false
		}
		for group := 0; group < 0x100; group += 0x40 {
			out.Bit(has(group, group+0x40))
			if !has(group, group+0x40) {
				continue
			}
			for run := group; run < group+0x40; run += 0x10 {
				out.Bit(has(run, run+0x10))
				if !has(run, run+0x10) {
					continue
				}
				for word := run; word < run+0x10; word += 4 {
					out.Bit(has(word, word+4))
					if !has(word, word+4) {
						continue
					}
					for k := word; k < word+4; k++ {
						b, ok := marked(k)
						out.Bit(ok)
						if ok {
							out.Bits(uint64(b), 8)
						}
					}
				}
			}
		}
	}
	seed := uint64(0x9E3779B97F4A7C15)
	next := func() uint64 { seed ^= seed << 13; seed ^= seed >> 7; seed ^= seed << 17; return seed }
	for trial := 0; trial < 2000; trial++ {
		var m markedBytes
		density := trial % 9 // 0: no byte, 8: every byte
		for k := range m.vals {
			if int(next()%8) < density {
				m.mark(k, byte(next()))
			}
		}
		var got, want bits.Writer
		maskBytes(&got, &m)
		old(&want, func(k int) (byte, bool) { return m.vals[k], m.has(k, 1) })
		g, _ := got.Bytes()
		w, _ := want.Bytes()
		if got.Len() != want.Len() || !slices.Equal(g, w) {
			t.Fatalf("trial %d: %d bits, want %d", trial, got.Len(), want.Len())
		}
	}
}
