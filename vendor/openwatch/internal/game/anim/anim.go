// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package anim reads the game's animation files (type 006; in the install a file's GUID is 0x0A00 and the low 48 bits of the 006
// GUID), as far as the server needs them: the mean pose of an idle animation, which is where the bones that carry a map object's
// physics bodies are (props.BonePose; docs/MAP-OBJECTS.md, the client's bodies for a model).
package anim

import (
	"encoding/binary"
	"errors"
	"math"
)

// Bone is the mean pose of a bone.
type Bone struct {
	Position    [3]float32 // metres
	HasPosition bool
	Rotation    [4]float32 // x y z w
	HasRotation bool
}

// file is an animation file. A read past its end gives zeros and sets short.
type file struct {
	data  []byte
	short bool
}

func (f *file) bytes(at, n int) []byte {
	if at < 0 || at > len(f.data)-n {
		f.short = true
		return make([]byte, n)
	}
	return f.data[at : at+n]
}

func (f *file) u16(at int) int { return int(binary.LittleEndian.Uint16(f.bytes(at, 2))) }
func (f *file) i32(at int) int { return int(int32(binary.LittleEndian.Uint32(f.bytes(at, 4)))) }
func (f *file) u64(at int) int { return int(binary.LittleEndian.Uint64(f.bytes(at, 8))) }

// Means are the mean poses of the bones that have a key, by bone id.
//
// The layout is little endian, as OWLib's teAnimation and tools/extract_idle_poses.py of ow-private-server@adcd74e1ac read it. The
// header has the number of bones (u16 at 2), the start of their ids (u64 at 48, an i32 each) and the start of their entries (u64
// at 72, 32 bytes each). An entry has the number of its position keys (u16 at 2) and rotation keys (u16 at 4), and where each
// of the two lists starts (i32 at 24 and at 28), in units of 4 bytes from the entry itself.
func Means(data []byte) (map[uint32]Bone, error) {
	f := &file{data: data}
	out := map[uint32]Bone{}
	bones, ids, entries := f.u16(2), f.u64(48), f.u64(72)
	for k := 0; k < bones && !f.short; k++ {
		id, entry := uint32(f.i32(ids+4*k)), entries+32*k
		var b Bone
		if n := f.u16(entry + 2); n > 0 {
			b.Position, b.HasPosition = f.meanPosition(entry+4*f.i32(entry+24), n), true
		}
		if n := f.u16(entry + 4); n > 0 {
			b.Rotation, b.HasRotation = f.meanRotation(entry+4*f.i32(entry+28), n), true
		}
		if b.HasPosition || b.HasRotation {
			out[id] = b
		}
	}
	if f.short {
		return nil, errors.New("anim: the file ends before what its tables name")
	}
	return out, nil
}

// meanPosition is the mean of n keys of three float32, each counting the same whatever its time.
func (f *file) meanPosition(at, n int) [3]float32 {
	var sum [3]float64
	for k := range n {
		key := f.bytes(at+12*k, 12)
		for i := range sum {
			sum[i] += float64(math.Float32frombits(binary.LittleEndian.Uint32(key[4*i:])))
		}
	}
	var out [3]float32
	for i := range out {
		out[i] = float32(sum[i] / float64(n))
	}
	return out
}

// meanRotation is the mean of n packed keys. A quaternion and its negative are one rotation, so each key is added on the first
// one's side.
func (f *file) meanRotation(at, n int) [4]float32 {
	var first, sum [4]float64
	for k := range n {
		q := unpackRotation(f.bytes(at+6*k, 6))
		if k == 0 {
			first = q
		}
		sign := 1.0
		if q[0]*first[0]+q[1]*first[1]+q[2]*first[2]+q[3]*first[3] < 0 {
			sign = -1
		}
		for i := range sum {
			sum[i] += sign * q[i]
		}
	}
	length := math.Sqrt(sum[0]*sum[0] + sum[1]*sum[1] + sum[2]*sum[2] + sum[3]*sum[3])
	if length == 0 {
		length = 1
	}
	var out [4]float32
	for i := range out {
		out[i] = float32(sum[i] / length)
	}
	return out
}

// unpackRotation is a unit quaternion of three u16 words, which leave out its largest component: the top bits of the second and the
// first word are that one's index, the rest are the others in order, each a range that stands for -1/sqrt 2 to 1/sqrt 2.
func unpackRotation(key []byte) [4]float64 {
	a, b, c := binary.LittleEndian.Uint16(key), binary.LittleEndian.Uint16(key[2:]), binary.LittleEndian.Uint16(key[4:])
	missing := int(b>>15)*2 + int(a>>15)
	parts := [3]float64{float64(a&0x7FFF) / 32767, float64(b&0x7FFF) / 32767, float64(c) / 65535}
	var q [4]float64
	rest, next := 1.0, 0
	for i := range q {
		if i == missing {
			continue
		}
		q[i] = (parts[next]*2 - 1) / math.Sqrt2
		rest -= q[i] * q[i]
		next++
	}
	q[missing] = math.Sqrt(max(rest, 0))
	return q
}
