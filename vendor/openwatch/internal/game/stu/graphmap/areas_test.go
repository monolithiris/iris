// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"math"
	"testing"
)

// A placeable whose area its own map's chunk does not hold takes the area of that uuid from another map's chunk whose box
// holds it, not a namesake elsewhere, and none when no box does; a turned box holds by its own frame.
func TestAnAreaMissingFromItsMapIsTakenWhereItsBoxHoldsThePlaceable(t *testing.T) {
	t.Parallel()
	id := [16]byte{1}
	turn := float32(math.Sqrt(0.5)) // a quarter turn about +Y
	far := []box{{rotation: [4]float32{0, 0, 0, 1}, centre: [3]float32{100, 0, 0}, half: [3]float32{1, 1, 1}}}
	near := []box{{rotation: [4]float32{0, turn, 0, turn}, centre: [3]float32{0, 0, 0}, half: [3]float32{4, 1, 0.5}}}
	o := &otherAreas{all: map[[16]byte][][]box{id: {far, near}}}
	if got := o.find(id, [3]float32{0, 0, 3}); len(got) != 1 || got[0].centre != near[0].centre {
		t.Fatalf("the area found is %+v, want the turned box around the placeable", got)
	}
	if got := o.find(id, [3]float32{3, 0, 0}); got != nil {
		t.Fatalf("a point past the turned box's narrow side found %+v", got)
	}
}

// Catches: the area chunk read as one box list counted by the u32 at +12, where the client reads five u16 counts
// (boxes, spheres, capsules, two unused kinds) and their lists at the body offsets at +24: an area of 3 boxes and a sphere
// (65539) read 3 boxes and lost the sphere; a capsule area read nothing.
func TestAnAreaReadsItsBoxesSpheresAndCapsules(t *testing.T) {
	t.Parallel()
	f := func(b []byte, fs ...float32) []byte {
		for _, x := range fs {
			b = binary.LittleEndian.AppendUint32(b, math.Float32bits(x))
		}
		return b
	}
	var shapes []byte
	shapes = f(shapes, 0, 0, 0, 1, 10, 0, 0, 1, 2, 3) // box
	shapes = f(shapes, 0, 5, 0, 2)                    // sphere
	shapes = f(shapes, 0, 0, 0, 1, 0, 0, 50, 4, 1, 0) // capsule
	body := make([]byte, 44)
	binary.LittleEndian.PutUint16(body[12:], 1)
	binary.LittleEndian.PutUint16(body[14:], 1)
	binary.LittleEndian.PutUint16(body[16:], 1)
	for k, at := range []uint32{44, 84, 100, 140, 140} {
		binary.LittleEndian.PutUint32(body[24+4*k:], at)
	}
	body = append(body, shapes...)
	rec := make([]byte, 24)
	rec[0] = 7
	binary.LittleEndian.PutUint32(rec[20:], uint32(24+len(body)))
	rec = append(rec, body...)
	chunk := make([]byte, 16)
	binary.LittleEndian.PutUint32(chunk, 1)
	binary.LittleEndian.PutUint32(chunk[8:], 16)
	chunk = append(chunk, rec...)
	areas, err := areasOf(chunk)
	if err != nil {
		t.Fatal(err)
	}
	got := areas[[16]byte{7}]
	if len(got) != 3 || got[0].kind != shapeBox || got[0].half != [3]float32{1, 2, 3} || got[1].kind != shapeSphere ||
		got[1].radius != 2 || got[2].kind != shapeCapsule || got[2].length != 4 || got[2].radius != 1 {
		t.Fatalf("shapes = %+v", got)
	}
	if !got[1].holds([3]float32{0, 6.5, 0}) || got[1].holds([3]float32{0, 7, 0}) || !got[2].holds([3]float32{0, 2.9, 50}) {
		t.Error("the sphere or the capsule does not hold as the client's shape tests")
	}
	records := areaRecord(got)
	if len(records) != 3 || records[1].(Object)["shape"] != "sphere" || records[2].(Object)["shape"] != "capsule" {
		t.Errorf("records = %v", records)
	}
}
