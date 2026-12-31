// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package bits

import (
	"bytes"
	"math/rand"
	"testing"
)

// refWriter is the writer as it was, one bit at a time: the reference for the one that writes whole words.
type refWriter struct {
	buf   []byte
	count int
	marks []int
}

func (w *refWriter) put(value uint64, count int) {
	for len(w.buf)*8 < w.count+count {
		w.buf = append(w.buf, 0)
	}
	for i := 0; i < count; i++ {
		if value>>i&1 != 0 {
			w.buf[(w.count+i)/8] |= 1 << ((w.count + i) % 8)
		}
	}
	w.count += count
}

func (w *refWriter) align() {
	for len(w.buf)*8 < (w.count+7)&^7 {
		w.buf = append(w.buf, 0)
	}
	w.count = (w.count + 7) &^ 7
}

func (w *refWriter) appendAt(other *refWriter, base int) {
	marks := other.marks
	for i := 0; i <= other.count; i++ {
		for len(marks) > 0 && marks[0] == i {
			if missing := (-(base + w.count)) & 7; missing != 0 {
				w.put(0, missing)
			}
			marks = marks[1:]
		}
		if i < other.count {
			w.put(uint64(other.buf[i/8]>>(i%8))&1, 1)
		}
	}
}

// fill does the same random writes to both, and asks to nest them now and then.
func fill(r *rand.Rand, w *Writer, ref *refWriter, depth int) {
	for n := r.Intn(30); n > 0; n-- {
		switch r.Intn(7) {
		case 0, 1, 2: // value may hold more bits than count: only the low ones count
			count := r.Intn(65)
			value := r.Uint64()
			w.put(value, count)
			ref.put(value, count)
		case 3:
			w.Align()
			ref.align()
		case 4:
			w.AlignLater()
			ref.marks = append(ref.marks, ref.count)
		case 5:
			raw := []byte{byte(r.Intn(256)), byte(r.Intn(256))}
			w.Raw(raw)
			ref.put(uint64(raw[0]), 8)
			ref.put(uint64(raw[1]), 8)
		case 6:
			if depth < 3 {
				var innerW Writer
				var innerRef refWriter
				fill(r, &innerW, &innerRef, depth+1)
				base := r.Intn(16)
				w.AppendAt(&innerW, base)
				ref.appendAt(&innerRef, base)
			}
		}
	}
}

func TestTheWriterWritesWhatItWroteBitByBit(t *testing.T) {
	r := rand.New(rand.NewSource(174))
	for round := 0; round < 20000; round++ {
		var w Writer
		var ref refWriter
		fill(r, &w, &ref, 0)
		if w.count != ref.count || !bytes.Equal(w.buf, ref.buf) {
			t.Fatalf("round %d: %d bits %x, the reference's %d bits %x", round, w.count, w.buf, ref.count, ref.buf)
		}
	}
}

// A writer that is reset and written again holds exactly what a new one holds: nothing of the earlier stream is left in its buffer.
// Catches: a Reset that keeps bits, marks or the error of the last stream.
func TestAResetWriterWritesWhatANewOneWrites(t *testing.T) {
	var w Writer
	for round := 0; round < 5000; round++ {
		fill(rand.New(rand.NewSource(int64(round)+1<<40)), &w, &refWriter{}, 0) // leaves bits, marks and bytes behind
		w.Reset()
		var fresh Writer
		fill(rand.New(rand.NewSource(int64(round))), &fresh, &refWriter{}, 0)
		fill(rand.New(rand.NewSource(int64(round))), &w, &refWriter{}, 0)
		if w.count != fresh.count || !bytes.Equal(w.buf, fresh.buf) || w.err != fresh.err {
			t.Fatalf("round %d: reused %d bits %x, new %d bits %x", round, w.count, w.buf, fresh.count, fresh.buf)
		}
	}
}

// The public writes keep their wire form: read back through the Reader.
func TestWrittenValuesReadBack(t *testing.T) {
	var w Writer
	w.Bit(true)
	w.Bits(0x155, 9)
	w.Signed(-3, 7)
	w.VarA(1 << 20)
	w.VarB(300)
	w.WU16(9)
	w.WU32(1 << 20)
	w.Bits(^uint64(0), 64)
	w.Align()
	data, err := w.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	r := NewReader(data)
	if !r.Bit() {
		t.Error("bit")
	}
	if got := r.Bits(9); got != 0x155 {
		t.Errorf("bits %x", got)
	}
	r.Bits(7)
	if got := r.VarA(); got != 1<<20 {
		t.Errorf("VarA %d", got)
	}
}

// Two writers of the same writes are Equal; a bit flipped, a bit more or a mark more is not.
func TestEqualIsTheSameBitsAndMarks(t *testing.T) {
	for round := 0; round < 5000; round++ {
		var a, b Writer
		fill(rand.New(rand.NewSource(int64(round))), &a, &refWriter{}, 0)
		fill(rand.New(rand.NewSource(int64(round))), &b, &refWriter{}, 0)
		if !a.Equal(&b) {
			t.Fatalf("round %d: the same writes are not equal", round)
		}
		if a.count > 0 {
			bit := round % a.count
			b.buf[bit/8] ^= 1 << (bit % 8)
			if a.Equal(&b) {
				t.Fatalf("round %d: bit %d of %d flipped is equal", round, bit, a.count)
			}
			b.buf[bit/8] ^= 1 << (bit % 8)
		}
		var more Writer
		fill(rand.New(rand.NewSource(int64(round))), &more, &refWriter{}, 0)
		if more.Bit(false); a.Equal(&more) {
			t.Fatalf("round %d: a 0 bit more is equal", round)
		}
		b.AlignLater()
		if a.Equal(&b) {
			t.Fatalf("round %d: a mark more is equal", round)
		}
	}
}

// A writer that failed stays as it was, whatever is appended.
func TestAFailedWriterWritesNoMore(t *testing.T) {
	var w, other Writer
	other.Bits(0xFF, 8)
	w.Bits(1, 1)
	w.Bits(4, 1) // does not fit
	w.Append(&other)
	if w.Err() == nil || w.Len() != 1 {
		t.Fatalf("err %v, %d bits", w.Err(), w.Len())
	}
}

func TestRawAndAppendKeepPartialBytesAfterReuse(t *testing.T) {
	raw := make([]byte, 137)
	for i := range raw {
		raw[i] = byte(i * 19)
	}
	var other Writer
	other.Raw(raw)
	other.Bits(5, 3)
	var w Writer
	for prefix := range 8 {
		for _, size := range []int{0, 1, 7, 8, 9, 65, len(raw)} {
			w.Raw(bytes.Repeat([]byte{0xff}, 300))
			w.Reset()
			var ref refWriter
			w.Bits(1<<prefix-1, prefix)
			ref.put(1<<prefix-1, prefix)
			w.Raw(raw[:size])
			for _, b := range raw[:size] {
				ref.put(uint64(b), 8)
			}
			w.Append(&other)
			for _, b := range raw {
				ref.put(uint64(b), 8)
			}
			ref.put(5, 3)
			if w.count != ref.count || !bytes.Equal(w.buf, ref.buf) {
				t.Fatalf("prefix %d, size %d: raw/append differs from the bit-by-bit writer", prefix, size)
			}
		}
	}
}

func BenchmarkAppend(b *testing.B) {
	var other Writer
	for i := 0; i < 400; i++ {
		other.Bits(uint64(i), 13)
	}
	for b.Loop() {
		var w Writer
		w.Bits(1, 3)
		w.Append(&other)
	}
}
