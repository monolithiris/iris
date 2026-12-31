// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package anim

import (
	"encoding/binary"
	"math"
	"testing"
)

// fileOfOneBone is a file with one bone of id 7: two position keys and two rotation keys, the second key the negative of the first.
func fileOfOneBone() []byte {
	b := make([]byte, 80+4+32+24+12)
	le := binary.LittleEndian
	le.PutUint16(b[2:], 1)
	le.PutUint64(b[48:], 80)
	le.PutUint64(b[72:], 84)
	le.PutUint32(b[80:], 7)
	entry := b[84:]
	le.PutUint16(entry[2:], 2)
	le.PutUint16(entry[4:], 2)
	le.PutUint32(entry[24:], 8)  // the positions, 32 bytes on
	le.PutUint32(entry[28:], 14) // the rotations, 56 bytes on
	for i, f := range []float32{1, 2, 3, 3, 4, 5} {
		le.PutUint32(entry[32+4*i:], math.Float32bits(f))
	}
	// w is left out (index 3); x, y and z are at the ends of their ranges, so w is 0 and the second key is the first's negative
	words := []uint16{0xFFFF, 0x8000 | 16384, 32768, 0x8000, 0x8000 | 16383, 32767}
	for i, w := range words {
		le.PutUint16(entry[56+2*i:], w)
	}
	return b
}

func TestMeansOfABone(t *testing.T) {
	bones, err := Means(fileOfOneBone())
	if err != nil {
		t.Fatal(err)
	}
	b, ok := bones[7]
	if !ok || len(bones) != 1 || !b.HasPosition || !b.HasRotation {
		t.Fatalf("bones %+v", bones)
	}
	if b.Position != [3]float32{2, 3, 4} {
		t.Errorf("position %v", b.Position)
	}
	// each key is (1/sqrt 2, ~0, ~0, 1/sqrt 2) or the same with -x
	if x, w := math.Abs(float64(b.Rotation[0])), float64(b.Rotation[3]); math.Hypot(x, w) < 0.999 {
		t.Errorf("rotation %v is no unit turn about x", b.Rotation)
	}
}

func TestAShortFileIsAnError(t *testing.T) {
	whole := fileOfOneBone()
	for n := range len(whole) {
		if bones, err := Means(whole[:n]); err == nil || bones != nil {
			t.Fatalf("%d of %d bytes: %v, %v", n, len(whole), bones, err)
		}
	}
}
