// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// The STUv2 blob writer of the synthetic model files below, after commit 3f81ba07 (its
// characterization_test.go): what ReadSkeleton and ModelHitShapes read, written by the test.
type stuField struct {
	hash uint32
	data []byte
}

type stuInstance struct {
	hash   uint32
	fields []stuField
}

type stuBlob struct {
	instances []stuInstance
	extraBags [][]stuField // bags for inline instances, after the instances' own
	dynamic   []byte
}

func le32(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }

func lef(v ...float32) []byte {
	var out []byte
	for _, x := range v {
		out = binary.LittleEndian.AppendUint32(out, math.Float32bits(x))
	}
	return out
}

func fld(hash uint32, data ...byte) stuField { return stuField{hash, data} }

// add appends an instance and returns its index.
func (b *stuBlob) add(hash uint32, fields ...stuField) int {
	b.instances = append(b.instances, stuInstance{hash, fields})
	return len(b.instances) - 1
}

// array puts elements in the dynamic data and returns the field value that points to them.
func (b *stuBlob) array(count int, elements []byte) []byte {
	at := len(b.dynamic)
	b.dynamic = append(b.dynamic, make([]byte, 16)...)
	start := len(b.dynamic)
	b.dynamic = append(b.dynamic, elements...)
	binary.LittleEndian.PutUint32(b.dynamic[at:], uint32(count))
	binary.LittleEndian.PutUint64(b.dynamic[at+8:], uint64(start))
	return le32(uint32(at))
}

// inlineBase is the bag number of the first inline instance: more than the instances the model has.
const inlineBase = 1000

func (b *stuBlob) bytes() []byte {
	var bags [][]stuField
	for _, in := range b.instances {
		bags = append(bags, in.fields)
	}
	base := len(bags)
	bags = append(bags, b.extraBags...)
	n := len(b.instances)
	fix := func(data []byte, at int) {
		v := binary.LittleEndian.Uint32(data[at:])
		binary.LittleEndian.PutUint32(data[at:], v-inlineBase+uint32(base))
	}
	// the inline bag numbers, written as inlineBase + k, are rewritten to base + k wherever an inline field holds one
	for _, in := range b.instances {
		for _, x := range in.fields {
			if len(x.data) >= 4 && x.hash == fieldFlags {
				fix(x.data, 0)
			}
		}
	}
	var infos, body []byte
	for i, in := range b.instances {
		size := 4
		for _, x := range in.fields {
			size += len(x.data)
		}
		infos = append(infos, le32(in.hash)...)
		infos = append(infos, 0, 0, 0, 0, 0, 0, 0, 0)
		infos = append(infos, le32(uint32(size))...)
		body = append(body, le32(uint32(i))...)
		for _, x := range in.fields {
			body = append(body, x.data...)
		}
	}
	const header = 36
	outerAt := header + len(infos)
	entriesAt := outerAt + 8*len(bags)
	var outer, entries []byte
	for _, bag := range bags {
		outer = append(outer, le32(uint32(len(bag)))...)
		outer = append(outer, le32(uint32(entriesAt+len(entries)))...)
		for _, x := range bag {
			entries = append(entries, le32(x.hash)...)
			entries = append(entries, le32(uint32(len(x.data)))...)
		}
	}
	dynamicAt := entriesAt + len(entries)
	bodyAt := dynamicAt + len(b.dynamic)
	head := make([]byte, header)
	binary.LittleEndian.PutUint32(head[0:], uint32(n))
	binary.LittleEndian.PutUint32(head[4:], header)
	binary.LittleEndian.PutUint32(head[16:], uint32(len(bags)))
	binary.LittleEndian.PutUint32(head[20:], uint32(outerAt))
	binary.LittleEndian.PutUint32(head[24:], uint32(len(b.dynamic)))
	binary.LittleEndian.PutUint32(head[28:], uint32(dynamicAt))
	binary.LittleEndian.PutUint32(head[32:], uint32(bodyAt))
	var out []byte
	for _, part := range [][]byte{head, infos, outer, entries, b.dynamic, body} {
		out = append(out, part...)
	}
	return out
}

// A model with a skeleton chunk of two bones, two hard points in its MSTU chunk and three list entries: a hit sphere with a
// region, a hit capsule without one, and a physics capsule (motion 0) that is no hit volume.
//
// The bones (mskl): 1 the root at the origin, 2 its child at (0, 1, 0) in the model, turned a quarter turn about y. The hard
// points: 5 on bone 2 at (0, 0, 0.5) in the bone's frame, 7 on bone 1 at (-0.25, 0.5, 0).

// mskl is a skeleton chunk: the header's offsets (hierarchy +0, bind pose +24, bone numbers +48) and the bone count at +92.
func mskl(ids []uint32, parents []int16, rotations []Quat, translations []Vec) []byte {
	const header = 128
	n := len(ids)
	hierarchy := header
	bind := hierarchy + 6*n
	bind += (16 - bind%16) % 16
	numbers := bind + 48*n
	out := make([]byte, numbers+4*n)
	binary.LittleEndian.PutUint64(out[0:], uint64(hierarchy))
	binary.LittleEndian.PutUint64(out[24:], uint64(bind))
	binary.LittleEndian.PutUint64(out[48:], uint64(numbers))
	binary.LittleEndian.PutUint16(out[92:], uint16(n))
	for i := range ids {
		binary.LittleEndian.PutUint16(out[hierarchy+6*i+4:], uint16(parents[i]))
		at := bind + 48*i
		copy(out[at:], lef(rotations[i][0], rotations[i][1], rotations[i][2], rotations[i][3], 1, 1, 1, 0))
		copy(out[at+32:], lef(translations[i][0], translations[i][1], translations[i][2]))
		binary.LittleEndian.PutUint32(out[numbers+4*i:], ids[i])
	}
	return out
}

// twoChunks is a model file of an MSTU chunk holding the blob and a skeleton chunk.
func twoChunks(blob, skeleton []byte) []byte {
	payload := binary.LittleEndian.AppendUint64(nil, 16)
	payload = binary.LittleEndian.AppendUint64(payload, uint64(len(blob)))
	payload = append(payload, blob...)
	chunk := func(ident uint32, body []byte) []byte {
		head := make([]byte, 16)
		binary.LittleEndian.PutUint32(head, ident)
		binary.LittleEndian.PutUint32(head[4:], uint32(len(body)))
		binary.LittleEndian.PutUint32(head[8:], uint32(len(body)))
		binary.LittleEndian.PutUint16(head[12:], chunkTag)
		return append(head, body...)
	}
	body := append(chunk(0x4D535455, payload), chunk(0x6D736B6C, skeleton)...) // "MSTU", "mskl"
	out := make([]byte, 16)
	binary.LittleEndian.PutUint32(out, chunkMagic)
	binary.LittleEndian.PutUint32(out[8:], uint32(16+len(body)))
	return append(out, body...)
}

// unswap undoes (and does) the byte swaps of a stored asset reference: the four swaps are of disjoint bytes.
func unswap(v uint64) uint64 {
	swap := func(v uint64, a, b int) uint64 {
		x, y := uint(a*8), uint(b*8)
		ba, bb := v>>x&0xFF, v>>y&0xFF
		v &^= 0xFF<<x | 0xFF<<y
		return v | bb<<x | ba<<y
	}
	return swap(swap(swap(swap(v, 0, 3), 7, 1), 2, 6), 4, 5)
}

func skeletalModel(region uint64) []byte {
	var b stuBlob
	list := b.add(0x11111111)
	b.add(classHardpoint, fld(fieldNodeID, binary.LittleEndian.AppendUint64(nil, HardpointKind<<48|5)...),
		fld(fieldTranslation, lef(0, 0, 0.5)...), fld(fieldParent, le32(2)...))
	b.add(classHardpoint, fld(fieldNodeID, binary.LittleEndian.AppendUint64(nil, HardpointKind<<48|7)...),
		fld(fieldTranslation, lef(-0.25, 0.5, 0)...), fld(fieldParent, le32(1)...))
	sphere := b.add(hashSphere, fld(fieldCentre, lef(0, 0.2, 0)...), fld(fieldRadius, lef(0.3)...))
	capsule := b.add(hashCapsule, fld(fieldPointB, lef(0, 1, 0)...), fld(fieldRadius, lef(0.1)...))
	head := b.add(stuname.STUHitVolumeHash, fld(fieldRegion, binary.LittleEndian.AppendUint64(nil, region)...))
	body := b.add(stuname.STUHitVolumeHash)
	physics := b.add(stuname.STURigidBodyShapeHash)
	var entries []byte
	count := 0
	entry := func(shape, holder int, motion byte, bone uint32) {
		w := b.add(0x22222222, fld(fieldShape, le32(uint32(shape))...), fld(fieldHolder, le32(uint32(holder))...),
			fld(fieldMotion, motion), fld(fieldNode, le32(bone)...))
		entries = append(entries, le32(uint32(w))...)
		entries = append(entries, 0, 0, 0, 0)
		count++
	}
	entry(sphere, head, 1, 2)
	entry(capsule, body, 1, 1)
	entry(capsule, physics, 0, 1)
	b.instances[list].fields = []stuField{fld(fieldShapes, b.array(count, entries)...)}
	quarter := Quat{0, float32(math.Sqrt2 / 2), 0, float32(math.Sqrt2 / 2)}
	skeleton := mskl([]uint32{1, 2}, []int16{-1, 0}, []Quat{{0, 0, 0, 1}, quarter}, []Vec{{}, {0, 1, 0}})
	return twoChunks(b.bytes(), skeleton)
}

// syntheticSkeletal is the model with its head sphere's region stored as the game stores an asset reference: keyed by the
// blob's header and the field (stu.AssetGUID reads it back).
func syntheticSkeletal() []byte {
	draft := skeletalModel(1)
	blob := chunks(draft)["MSTU"][16:]
	key := unswap(stu.AssetGUID(blob, fieldRegion, 1)) ^ 1 // the stored value is unswap(guid) ^ key
	return skeletalModel(unswap(guidname.HitPartHead) ^ key)
}

func nearVec(a, b Vec) bool {
	return math.Abs(float64(a[0]-b[0])) < 1e-5 && math.Abs(float64(a[1]-b[1])) < 1e-5 && math.Abs(float64(a[2]-b[2])) < 1e-5
}

// The hard points hang on the skeleton chunk's bones: hard point 5's (0, 0, 0.5) on bone 2, turned a quarter turn about y and
// 1 m up, is at (0.5, 1, 0); hard point 7 on the root at its own place. A clip's pose that turns bone 2 back moves 5 to
// (0, 1, 0.5).
func TestTheHardPointsHangOnTheSkeletonChunksBones(t *testing.T) {
	t.Parallel()
	sk, err := ReadSkeleton(syntheticSkeletal())
	if err != nil {
		t.Fatal(err)
	}
	five, forward, ok := sk.Hardpoint(HardpointKind<<48|5, nil)
	if !ok || !nearVec(five, Vec{0.5, 1, 0}) || !nearVec(forward, Vec{1, 0, 0}) {
		t.Fatalf("hard point 5: %v forward %v ok %v", five, forward, ok)
	}
	if seven, _, ok := sk.Hardpoint(HardpointKind<<48|7, nil); !ok || !nearVec(seven, Vec{-0.25, 0.5, 0}) {
		t.Fatalf("hard point 7: %v ok %v", seven, ok)
	}
	pose := map[uint32]BonePose{2: {Rotation: Quat{0, 0, 0, 1}, HasRotation: true}}
	if posed, _, ok := sk.Hardpoint(HardpointKind<<48|5, pose); !ok || !nearVec(posed, Vec{0, 1, 0.5}) {
		t.Fatalf("hard point 5 posed: %v ok %v", posed, ok)
	}
}

// The hit volumes are the motion-1 entries, placed by their bones: the sphere on bone 2 (its centre 0.2 m up the bone) at
// (0, 1.2, 0) with the region its holder names, the capsule on the root as it is; the physics entry is not one.
func TestTheHitVolumesAreTheModelsMotionOneEntriesOnTheirBones(t *testing.T) {
	t.Parallel()
	volumes, err := ModelHitVolumes(syntheticSkeletal(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(volumes) != 2 {
		t.Fatalf("%d volumes: %+v", len(volumes), volumes)
	}
	head, body := volumes[0], volumes[1]
	if !nearVec(head.A, Vec{0, 1.2, 0}) || head.A != head.B || head.Radius != 0.3 || head.Bone != 2 || head.Region != guidname.HitPartHead {
		t.Errorf("the sphere: %+v", head)
	}
	if !nearVec(body.A, Vec{}) || !nearVec(body.B, Vec{0, 1, 0}) || body.Radius != 0.1 || body.Bone != 1 || body.Region != 0 {
		t.Errorf("the capsule: %+v", body)
	}
	// a pose that lifts bone 2 lifts the sphere
	lifted, err := ModelHitVolumes(syntheticSkeletal(), map[uint32]BonePose{2: {Position: Vec{0, 1.5, 0}, HasPosition: true}})
	if err != nil || !nearVec(lifted[0].A, Vec{0, 1.7, 0}) {
		t.Errorf("the lifted sphere: %+v (%v)", lifted, err)
	}
}

// Reach is the top and the radius of a model's shapes around its upright axis.
func TestReachIsTheTopAndTheRadiusOfTheShapes(t *testing.T) {
	t.Parallel()
	top, radius, ok := Reach([]Shape{
		{Kind: Capsule, A: Vec{0, 0.5, 0}, B: Vec{0, 1.5, 0}, Radius: 0.5},
		{Kind: Sphere, Centre: Vec{0.6, 0.2, 0.8}, Radius: 0.25},
	})
	if !ok || math.Abs(top-2) > 1e-6 || math.Abs(radius-1.25) > 1e-6 {
		t.Fatalf("top %v radius %v ok %v", top, radius, ok)
	}
	if _, _, ok := Reach(nil); ok {
		t.Fatal("no shapes reach somewhere")
	}
}
