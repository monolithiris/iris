// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"
	"math"
	"testing"
)

// A bone's MSTU record names no parent; the skeleton chunk does, and the record's translation and rotation are local to it. Bone 3
// stands at bone 2's place (no translation of its own), and bone 2, which only the skeleton chunk holds, is 1 m up and turned a
// quarter turn about y. A hard point numbered 2 does not stand in for the bone. A physics capsule
// from (0, 0, 0) to (0, 0, 0.5) on bone 3 is then from (0, 1, 0) to (0.5, 1, 0), not at the origin as a root bone would put it
// (Eichenwalde's gate 0x16B8 hangs its body hulls on two such bones under its leaves).
func TestAPartOnAChildBoneHangsOnItsSkeletonParent(t *testing.T) {
	t.Parallel()
	quarter := Quat{0, float32(math.Sqrt2 / 2), 0, float32(math.Sqrt2 / 2)}
	var b stuBlob
	list := b.add(0x11111111)
	bone := func(number uint32, fields ...stuField) {
		b.add(classBone, append([]stuField{fld(fieldNodeID, binary.LittleEndian.AppendUint64(nil, BoneKind<<48|uint64(number))...)}, fields...)...)
	}
	bone(1)
	bone(3)
	// Bone 2 is in the skeleton chunk alone; a hard point has its number, 5 m out on bone 1.
	b.add(classHardpoint, fld(fieldNodeID, binary.LittleEndian.AppendUint64(nil, HardpointKind<<48|2)...),
		fld(fieldTranslation, lef(5, 0, 0)...), fld(fieldParent, le32(1)...))
	capsule := b.add(hashCapsule, fld(fieldPointB, lef(0, 0, 0.5)...), fld(fieldRadius, lef(0.1)...))
	holder := b.add(builders[0].class)
	w := b.add(0x22222222, fld(fieldShape, le32(uint32(capsule))...), fld(fieldHolder, le32(uint32(holder))...), fld(fieldMotion, 0),
		fld(fieldNode, le32(3)...))
	b.instances[list].fields = []stuField{fld(fieldShapes, b.array(1, append(le32(uint32(w)), 0, 0, 0, 0))...)}
	skeleton := mskl([]uint32{1, 2, 3}, []int16{-1, 0, 1}, []Quat{{0, 0, 0, 1}, quarter, quarter}, []Vec{{}, {0, 1, 0}, {0, 1, 0}})
	data := twoChunks(b.bytes(), skeleton)
	rig, err := ModelRig(data, Mover)
	if err != nil {
		t.Fatal(err)
	}
	shapes := rig.Posed(nil)
	if len(shapes) != 1 {
		t.Fatalf("%d shapes, want the capsule", len(shapes))
	}
	if s := shapes[0]; !nearVec(s.A, Vec{0, 1, 0}) || !nearVec(s.B, Vec{0.5, 1, 0}) {
		t.Fatalf("capsule from %v to %v, want (0, 1, 0) to (0.5, 1, 0)", s.A, s.B)
	}
	points, err := ModelHardPoints(data)
	if err != nil || !nearVec(points[2].T, Vec{5, 0, 0}) {
		t.Fatalf("hard point 2 at %v (%v), want (5, 0, 0)", points[2].T, err)
	}
}
