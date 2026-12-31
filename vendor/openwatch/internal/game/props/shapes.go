// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"encoding/binary"
	"math"
)

// Kind is the kind of a model shape.
type Kind int

// The kinds of model shapes.
const (
	Mesh Kind = iota
	Hull
	Capsule
	Sphere
)

// Record is a mesh triangle as the 32-byte records of chunk 0x11 hold it: corners, the wing vertices (the far
// corner of the neighbour across each edge, -1 none), mask and surface.
// Number is its place in the mesh's whole list, which the BVH's leaves name (a shape keeps only the records that stop its
// category).
type Record struct {
	A, B, C       int32
	W0, W1, W2    int32
	Mask, Surface uint16
	Number        int32
}

// Node is a mesh's BVH node as the engine keeps it (32 B: box, i32 +0x18, u16 mask, u8 axis +0x1E, u8 count +0x1F).
// A leaf (Count > 0) holds the triangles Next to Next + Count - 1; an inner node splits along Axis, its left child
// the next node and its right child Next nodes on (glorp-doom's).
type Node struct {
	Next        int32
	Axis, Count uint8
}

// Nodes are the BVH nodes of raw, 32 bytes each.
func Nodes(raw []byte) []Node {
	out := make([]Node, len(raw)/32)
	for k := range out {
		at := 32 * k
		out[k] = Node{Next: int32(binary.LittleEndian.Uint32(raw[at+24:])), Axis: raw[at+30], Count: raw[at+31]}
	}
	return out
}

// HalfEdge is a polytope's half edge: twin offset, origin vertex, face and next half edge.
type HalfEdge struct {
	Twin, Origin, Face, Next int
}

// Shape is a physics shape of a model that stops the category, in model space, as the engine keeps it. A mesh's
// triangles carry their own masks; the other shapes the holder's.
type Shape struct {
	Kind Kind
	Mask int
	// Mesh: Vertices, Records and the BVH's Nodes (none: the sweeps walk in number order).
	Vertices []Vec
	Records  []Record
	Nodes    []Node
	// Hull: Centroid, Vertices, Planes (normal, offset), Faces (first half edge of each) and Half edges.
	Centroid Vec
	Planes   [][4]float32
	Faces    []int
	Half     []HalfEdge
	// Capsule: A, B and Radius; Sphere: Centre and Radius.
	A, B, Centre Vec
	Radius       float32
	// Node is the model node (bone) the shape hangs on, 0 for none: the sub-index of the parent frame a hero standing on the shape
	// gets.
	Node uint32
}

// ModelShapes are the physics shapes of a 00C model that stop the category, in model space. Only the static ones
// (staticPart), each moved to its node's place in the model.
func ModelShapes(data []byte, category int) ([]Shape, error) {
	return ModelShapesPosed(data, category, nil)
}

// ModelShapesVisible is ModelShapes for an instance that shows the visibility mask (looks.go): the parts of motion type 2 that
// are in none of its sets are left out, as the client makes no body of them.
func ModelShapesVisible(data []byte, category int, visible uint64) ([]Shape, error) {
	rig, err := modelRig(data, category, visible)
	if err != nil {
		return nil, err
	}
	return rig.Posed(nil), nil
}

// ModelShapesPosed is ModelShapes with the bones moved by an animation: the animation's positions and rotations are put on the bones before the
// node frames are worked out (the bodies of an animated model hang on the animated pose; see pose for how they are put).
func ModelShapesPosed(data []byte, category int, poses map[uint32]BonePose) ([]Shape, error) {
	rig, err := ModelRig(data, category)
	if err != nil {
		return nil, err
	}
	return rig.Posed(poses), nil
}

// entryShape is the shape of a list entry (its wrapper), in its node's frame, when it stops the category: a static one, or
// (moving) one of a holder the client does not make static, the bodies a graph moves or the engine simulates (a barrier's, a
// turret's), after commit c6a7e5c6 (props/shapes.go ModelAllShapes). A sensor is none.
func (s *structured) entryShape(wrapper, category int) (shape Shape, moving, ok bool) {
	ref := s.ref(wrapper, fieldShape)
	holder := s.ref(wrapper, fieldHolder)
	if ref < 0 || holder < 0 {
		return Shape{}, false, false
	}
	moving = !s.staticPart(wrapper, holder)
	if moving && s.byteOf(s.fields[holder], fieldSensor, 0) != 0 {
		return Shape{}, false, false
	}
	shape, ok = s.shapeOf(ref, s.mask(holder), category)
	return shape, moving, ok
}

// shapeOf is the shape an instance is, by its type, with the holder's mask; false when it is none or does not stop the category.
func (s *structured) shapeOf(shape, mask, category int) (Shape, bool) {
	fields := s.fields[shape]
	switch s.hashes[shape] {
	case hashMesh:
		return s.meshShape(shape, mask, category)
	case hashConvex:
		if mask&category == 0 {
			return Shape{}, false
		}
		return s.hullShape(shape, mask)
	case hashCapsule:
		if mask&category == 0 {
			return Shape{}, false
		}
		return Shape{Kind: Capsule, Mask: mask, A: vector(s.raw(fields, fieldPointA)),
			B: vector(s.raw(fields, fieldPointB)), Radius: float(s.raw(fields, fieldRadius))}, true
	case hashSphere:
		if mask&category == 0 {
			return Shape{}, false
		}
		return Shape{Kind: Sphere, Mask: mask, Centre: vector(s.raw(fields, fieldCentre)),
			Radius: float(s.raw(fields, fieldRadius))}, true
	}
	return Shape{}, false
}

// meshShape is a triangle mesh with the records that stop the category (each record carries its own mask).
func (s *structured) meshShape(shape, mask, category int) (Shape, bool) {
	var points []Vec
	for _, raw := range s.array(shape, fieldVertices, 16) {
		points = append(points, vector(raw))
	}
	var raw []byte
	for _, part := range s.array(shape, fieldTriangles, 1) {
		raw = append(raw, part...)
	}
	var records []Record
	for k := 0; k+32 <= len(raw); k += 32 {
		r := Record{
			A: int32(u32(raw, k)), B: int32(u32(raw, k+4)), C: int32(u32(raw, k+8)),
			W0: int32(u32(raw, k+12)), W1: int32(u32(raw, k+16)), W2: int32(u32(raw, k+20)),
			Surface: binary.LittleEndian.Uint16(raw[k+26:]), Mask: binary.LittleEndian.Uint16(raw[k+28:]), Number: int32(k / 32),
		}
		if int(r.Mask)&category != 0 && int(max(r.A, r.B, r.C)) < len(points) {
			for _, w := range []*int32{&r.W0, &r.W1, &r.W2} {
				if *w < 0 || int(*w) >= len(points) {
					*w = -1
				}
			}
			records = append(records, r)
		}
	}
	if len(records) == 0 {
		return Shape{}, false
	}
	var nodes []byte
	for _, part := range s.array(shape, fieldNodes, 1) {
		nodes = append(nodes, part...)
	}
	return Shape{Kind: Mesh, Mask: mask, Vertices: points, Records: records, Nodes: Nodes(nodes)}, true
}

// hullShape is a convex polytope: vertices, planes, face loops of half edges, and the centroid.
func (s *structured) hullShape(shape, mask int) (Shape, bool) {
	var points []Vec
	for _, raw := range s.array(shape, fieldVertices, 12) {
		points = append(points, vector(raw))
	}
	var planes [][4]float32
	for _, raw := range s.array(shape, fieldPlanes, 16) {
		planes = append(planes, [4]float32{f32at(raw, 0), f32at(raw, 4), f32at(raw, 8), f32at(raw, 12)})
	}
	var edges []byte
	for _, part := range s.array(shape, fieldHalfEdges, 1) {
		edges = append(edges, part...)
	}
	var half []HalfEdge // faces as loops of half edges {s8 twin, u8 origin, u8 face, u8 next}
	for n := 0; n < len(edges)/4; n++ {
		half = append(half, HalfEdge{int(int8(edges[4*n])), int(edges[4*n+1]), int(edges[4*n+2]), int(edges[4*n+3])})
	}
	var faceBytes []byte
	for _, part := range s.array(shape, fieldFaces, 1) {
		faceBytes = append(faceBytes, part...)
	}
	faces := make([]int, len(faceBytes))
	for k, b := range faceBytes {
		faces[k] = int(b)
	}
	if len(points) == 0 || len(planes) != len(faces) {
		return Shape{}, false
	}
	return Shape{Kind: Hull, Mask: mask, Centroid: vector(s.raw(s.fields[shape], fieldCentroid)),
		Vertices: points, Planes: planes, Faces: faces, Half: half}, true
}

// AtNode is a model shape moved to its node's place in the model (float32).
func AtNode(s Shape, f Frame) Shape {
	switch s.Kind {
	case Mesh:
		points := make([]Vec, len(s.Vertices))
		for i, p := range s.Vertices {
			points[i] = moved(p, f)
		}
		s.Vertices = points
	case Hull:
		t := f.T
		planes := make([][4]float32, len(s.Planes))
		for i, p := range s.Planes {
			n := rotate32(f.Q, Vec{p[0], p[1], p[2]})
			planes[i] = [4]float32{n[0], n[1], n[2], p[3] + (float32(float32(n[0]*t[0])+float32(n[1]*t[1])) + float32(n[2]*t[2]))}
		}
		points := make([]Vec, len(s.Vertices))
		for i, p := range s.Vertices {
			points[i] = moved(p, f)
		}
		s.Centroid, s.Vertices, s.Planes = moved(s.Centroid, f), points, planes
	case Capsule:
		s.A, s.B = moved(s.A, f), moved(s.B, f)
	case Sphere:
		s.Centre = moved(s.Centre, f)
	}
	return s
}

// Reach is how far a model's shapes reach from the model's origin: the height of their highest point over it and the radius of
// their farthest point from its vertical axis (y), each a capsule's or a sphere's radius out from its points; ok is false for no
// shapes. What a body made from the model takes up as a target's upright capsule. After commit
// 3f81ba07.
func Reach(shapes []Shape) (top, radius float64, ok bool) {
	reach := func(p Vec, r float32) {
		top = max(top, float64(p[1]+r))
		radius = max(radius, math.Hypot(float64(p[0]), float64(p[2]))+float64(r))
		ok = true
	}
	for _, s := range shapes {
		switch s.Kind {
		case Mesh, Hull:
			for _, p := range s.Vertices {
				reach(p, 0)
			}
		case Capsule:
			reach(s.A, s.Radius)
			reach(s.B, s.Radius)
		case Sphere:
			reach(s.Centre, s.Radius)
		}
	}
	return top, radius, ok
}
