// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"encoding/binary"
	"fmt"
	"math"

	"openwatch/internal/game/script/graph"
)

// A map's areas (chunk 0x0A) are the volumes placed entities name: lists of shapes in world space, not in the frame of the entity
// that names them. The chunk is {u32 count, u32, u32 offset of the first area, u32}; an area is a placeable, a 24-byte header
// {16-byte uuid, 4 bytes, u32 size} and its body. CODE, the client's maker of the area placeable: five u16
// counts at +12 of the body (boxes, spheres, capsules and two kinds no 1.74 area has) and their lists at the u32 body offsets at
// +24 + 4*kind: a box is 40 bytes (the rotation, a quaternion x y z w, the centre and the half extents), a sphere 16 (the centre,
// the radius), a capsule 40 (rotation, centre, its length along its own y and its radius, 4 bytes unused). MEASURED over the
// 130 area chunks: 7126 boxes, 31 spheres in 13 areas, 85 capsules in 65, none of the other two kinds. (The C++ server's recipe
// spawn_rooms read the u32 at +12 as the box count, its high bits the spheres' count; it agrees on the boxes of Dorado's room
// 1031.) An entity names its area by that uuid, in its target tag instance data (STUTargetTagInstanceData, m_area at +24 of
// the instance).
const (
	areaCounts  = 12 // five u16 shape counts
	areaOffsets = 24 // five u32 body offsets of the shape lists
	areaHead    = 44
)

// areaShapeBytes are the record sizes of the five shape kinds.
var areaShapeBytes = [5]int{40, 16, 40, 64, 88}

// The shape kinds of an area (graph.Shape's).
const (
	shapeBox     = 0
	shapeSphere  = 1
	shapeCapsule = 2
)

// box is a shape of an area, as it is written in the chunk: an oriented box, a sphere (centre and radius) or a capsule (rotation,
// centre, length and radius).
type box struct {
	kind     int
	rotation [4]float32 // x, y, z, w
	centre   [3]float32
	half     [3]float32
	length   float32
	radius   float32
}

// areasOf reads the areas of a map's chunk 0x0A by uuid. An area that does not read (its shapes run past its body, or it has a
// shape of a kind this reader does not know) is an error and names no shapes.
func areasOf(data []byte) (map[[16]byte][]box, error) {
	out, _, err := areasInOrder(data)
	return out, err
}

// areasInOrder is areasOf with the uuids of the areas read, in chunk order.
func areasInOrder(data []byte) (out map[[16]byte][]box, order [][16]byte, err error) {
	if len(data) < 12 {
		return nil, nil, fmt.Errorf("area chunk is shorter than its header")
	}
	count := int(binary.LittleEndian.Uint32(data))
	at := int(binary.LittleEndian.Uint32(data[8:]))
	out = make(map[[16]byte][]box, count)
	f32 := func(b []byte, at int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(b[at:])) }
	for n := range count {
		if at+24 > len(data) {
			return out, order, fmt.Errorf("area %d runs past the chunk", n)
		}
		size := int(binary.LittleEndian.Uint32(data[at+20:]))
		if size < 24+areaHead || at+size > len(data) {
			return out, order, fmt.Errorf("area %d has size %d", n, size)
		}
		id := [16]byte(data[at : at+16])
		body := data[at+24 : at+size]
		order = append(order, id)
		var counts, offsets [5]int
		for k := range 5 {
			counts[k] = int(binary.LittleEndian.Uint16(body[areaCounts+2*k:]))
			offsets[k] = int(binary.LittleEndian.Uint32(body[areaOffsets+4*k:]))
			if counts[k] > 0 && offsets[k]+areaShapeBytes[k]*counts[k] > len(body) {
				return out, order, fmt.Errorf("area %d: %d shapes of kind %d do not fit in %d bytes", n, counts[k], k, len(body))
			}
		}
		if counts[3]+counts[4] > 0 {
			return out, order, fmt.Errorf("area %d: shapes of a kind this reader does not know (%d and %d)", n, counts[3], counts[4])
		}
		for k := range counts[0] {
			r := offsets[0] + 40*k
			b := box{kind: shapeBox}
			for i := range 4 {
				b.rotation[i] = f32(body, r+4*i)
			}
			for i := range 3 {
				b.centre[i], b.half[i] = f32(body, r+16+4*i), f32(body, r+28+4*i)
			}
			out[id] = append(out[id], b)
		}
		for k := range counts[1] {
			r := offsets[1] + 16*k
			b := box{kind: shapeSphere, rotation: [4]float32{0, 0, 0, 1}, radius: f32(body, r+12)}
			for i := range 3 {
				b.centre[i] = f32(body, r+4*i)
			}
			out[id] = append(out[id], b)
		}
		for k := range counts[2] {
			r := offsets[2] + 40*k
			b := box{kind: shapeCapsule, length: f32(body, r+28), radius: f32(body, r+32)}
			for i := range 4 {
				b.rotation[i] = f32(body, r+4*i)
			}
			for i := range 3 {
				b.centre[i] = f32(body, r+16+4*i)
			}
			out[id] = append(out[id], b)
		}
		at += size
	}
	return out, order, nil
}

// areaRecord is the shapes of an area as the data holds them: a list of {rotation, centre, half} for a box, {shape "sphere",
// centre, radius} and {shape "capsule", rotation, centre, length, radius}.
func areaRecord(boxes []box) []any {
	out := make([]any, 0, len(boxes))
	list := func(fs []float32) []any {
		l := make([]any, 0, len(fs))
		for _, f := range fs {
			l = append(l, float32Value(f))
		}
		return l
	}
	for _, b := range boxes {
		switch b.kind {
		case shapeSphere:
			out = append(out, Object{"shape": "sphere", "centre": list(b.centre[:]), "radius": float32Value(b.radius)})
		case shapeCapsule:
			out = append(out, Object{"shape": "capsule", "rotation": list(b.rotation[:]), "centre": list(b.centre[:]),
				"length": float32Value(b.length), "radius": float32Value(b.radius)})
		default:
			out = append(out, Object{"rotation": list(b.rotation[:]), "centre": list(b.centre[:]), "half": list(b.half[:])})
		}
	}
	return out
}

// otherAreas are the areas of every map's area chunk, read the first time a placeable names an area its own map's chunk does
// not hold, after commit c6a7e5c6 (cmd/extract-objects otherAreas): MEASURED there, map 0xCE6's
// spawn room names an area only the chunk of map 0x891 (the same place in another variant) holds, its third box around the
// room's placeable.
type otherAreas struct {
	src Source
	all map[[16]byte][][]box
}

// find is the area of that uuid in a map's chunk whose boxes hold the placeable's position (the same place, not a namesake
// elsewhere); nil when none does.
func (o *otherAreas) find(id [16]byte, at [3]float32) []box {
	if o.all == nil {
		o.all = map[[16]byte][][]box{}
		for _, g := range o.src.OfType(TypeMapChunk) {
			if g>>32&0xFFFF != chunkAreas {
				continue
			}
			raw, err := o.src.Open(g)
			if err != nil {
				continue
			}
			areas, _ := areasOf(raw)
			for u, boxes := range areas {
				o.all[u] = append(o.all[u], boxes)
			}
		}
	}
	for _, boxes := range o.all[id] {
		for _, b := range boxes {
			if b.holds(at) {
				return boxes
			}
		}
	}
	return nil
}

// holds reports whether the shape holds a point, as graph.Box.Contains does (the client's shape tests, the surface outside).
func (b box) holds(at [3]float32) bool {
	g := graph.Box{Shape: graph.Shape(b.kind), Length: float64(b.length), Radius: float64(b.radius)}
	for i := range 4 {
		g.Rotation[i] = float64(b.rotation[i])
	}
	for i := range 3 {
		g.Centre[i], g.Half[i] = float64(b.centre[i]), float64(b.half[i])
	}
	return g.Contains([3]float64{float64(at[0]), float64(at[1]), float64(at[2])})
}
