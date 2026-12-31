// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"encoding/binary"
	"errors"
	"testing"
)

// emptyBlob is a cell blob with no voxels: its 17 table offsets at its end and both top masks empty.
func emptyBlob() []byte {
	blob := make([]byte, 0xA0)
	for k := 0; k < tables; k++ {
		binary.LittleEndian.PutUint64(blob[8*k:], 0xA0)
	}
	return blob
}

// A packed grid reads back as the grid it was packed from: its cells, their keys, boxes and shared blobs.
func TestAPackedGridReadsBackWithItsCells(t *testing.T) {
	t.Parallel()
	blob := emptyBlob()
	data := append(append([]byte{}, blob...), blob...)
	g, err := build(data, [][2]int{{0, 0xA0}, {0xA0, 0xA0}}, [][2]uint32{{0x80800800, 0}, {0x80800801, 0}, {0x81801802, 1}})
	if err != nil {
		t.Fatal(err)
	}
	packed, err := g.Encode()
	if err != nil {
		t.Fatal(err)
	}
	back, err := Decode(packed)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Cells()) != 3 || len(back.blobs) != 2 {
		t.Fatalf("%d cells over %d blobs, want 3 over 2", len(back.Cells()), len(back.blobs))
	}
	for i, c := range back.Cells() {
		want := g.Cells()[i]
		if c.Key != want.Key || c.Min != want.Min || c.Max != want.Max || c.blob != want.blob {
			t.Errorf("cell %d: %#x %v..%v blob %d, want %#x %v..%v blob %d", i, c.Key, c.Min, c.Max, c.blob, want.Key, want.Min, want.Max, want.blob)
		}
	}
	if back.Cells()[2].Min != [3]float32{2 * CellXZ, CellY, CellXZ} {
		t.Errorf("cell 0x81801802 starts at %v", back.Cells()[2].Min)
	}
	binary.LittleEndian.PutUint32(packed[8:], Version+1)
	if _, err := Decode(packed); !errors.Is(err, ErrFormat) {
		t.Errorf("a packed grid of another version: %v, want ErrFormat", err)
	}
}
