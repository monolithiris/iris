// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package collision is a map's static collision as the character mover sees it, and the queries the mover makes.
//
// Where it comes from (the client's map chunk 0x11): each map has one chunk file of type 0x11, GUID
// 0x0DD0001100000000 | the map's index. It holds the game's own physics shapes:
//
//	u32 count[4], u64 offset[4] slot 2: convex polytopes, slot 3: triangle meshes
//	mesh (56 B each): u64 nodes, verts, tris; u32 node count, vert count, tri count, depth; f32 area;
//	    u32 0, root mask, 0
//	    vertex: f32 x, y, z, 0; triangle (32 B): u32 v[3], i32 neighbour[3], u16 material, u16 surface,
//	    u16 mask, u16 0; BVH node (32 B, props.Nodes): box, i32 right child offset or first triangle, u16 mask,
//	    u8 axis, u8 triangle count (0: an inner node)
//	polytope (88 B): u64 verts, planes, half edges, faces; f32 centroid[3]; u32 vert, face, edge count;
//	    f32 volume, area, 3 x f32; u16 mask, u16 material, u32 flag, u32 0
//	    vertices f32[3]; faces u8 first edge; half edges {s8 twin, u8 origin, u8 face, u8 next}
//
// A triangle's mask is the query categories it stops. The mover queries with its team's proxy bit (0x08 team 0,
// 0x10 team 1): about a sixth of a map's triangles (the movement hull). The shots, the statescript casts (a dashing hero's
// dash aims with one) and the bots' sight query with the shots' bit (0x40): the detailed hull, about five times
// as many triangles, with openings the movement hull seals (on Hanamura a gap the body cannot pass is open to a
// shot and to the dash's ray, and the game dashes toward the point beyond it). The cache keeps both.
// Bit 0 of a triangle's surface marks one the client's probe passes over: it is no ground. The triangles whose mask is OutOfWorld alone
// stop no living hero and are kept apart from both hulls (Solids).
//
// The chunk does not hold the props the client makes from the map's entity placeables (fences, crates, clip
// boxes): their models' physics shapes are added from package props, each with the placeable's identifier when it
// has one, since such a prop exists only in the game modes that list it.
//
// The server reads the chunk from the player's own game install (package casc) once per map and keeps the mover's
// part in a cache file on the player's PC, <map>.col in the library's cache folder (the server builds a missing or
// outdated one the first time a match is played on that map). The cache keeps the shapes the way the client's
// physics engine has them (package contacts): each mesh's triangles in chunk order with their wing vertices, the
// polytopes whole, the props as their models' shapes placed with the placeable's translation, rotation and scale.
//
// Queries: the ground under a point (a vertical segment, what the mover's probe casts) on a grid of 2 m columns of
// triangles (the polytopes as the fans of their faces, capsule and sphere props as prisms), and World.Engine, the
// engine's shapes for the character's contacts.
package collision

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
)

// Categories and flags.
const (
	// Team0 and Team1 are the team proxy categories (STUDominoFlags team0Proxy, team1Proxy).
	Team0, Team1 = 0x08, 0x10
	// Mover is both team proxies.
	Mover = Team0 | Team1
	// Scene is the category of the solid scene (STUDominoFlags m_scene): the breakable railings and fences leave it out, the planters
	// and crates have it.
	Scene = 0x01
	// Shots is the category of the weapon traces, the statescript ray casts and the bots' sight: the detailed hull.
	Shots = 0x40
	// Sightline is the category of what stops the sight (STUDominoFlags m_sightline). A window stops the shots and not the sight.
	Sightline = 0x200
	// Hiding is the category of the map's faces that hide who is behind them: those that stop the sight and the shots both. It is for
	// the rays that ask the map alone (Blocked); an overlay takes it as either of the two.
	Hiding = everyOf | Sightline | Shots
	// everyOf in a category asks for the faces that stop all of its bits and not any of them (stops). A mask has 16 bits.
	everyOf = 1 << 16
	// Kept is what the cache holds of a map's chunk.
	Kept = Mover | Shots
	// NotGround is the surface bit the probe does not stand on.
	NotGround = 0x1
	// OutOfWorld is the mask of the map's out-of-world solids (Solid): a shape whose mask is this bit alone (m_spectator), which no
	// living hero's query stops at (docs/MAP-OBJECTS.md, "Kill volumes").
	OutOfWorld = 0x02
	chunkType  = 0x11
)

// ErrCollision is the error of collision data that cannot be used.
var ErrCollision = errors.New("collision")

func failf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrCollision, fmt.Sprintf(format, args...))
}

// ChunkGUID is the GUID of a map's collision chunk.
func ChunkGUID(mapGUID uint64) uint64 {
	return guidname.TypeMapChunk | chunkType<<32 | (mapGUID & 0xFFFFFFFF)
}

type reader struct {
	data []byte
	err  error
}

func (r *reader) u32(at uint64) uint32 {
	if at+4 > uint64(len(r.data)) {
		r.err = failf("read past the chunk")
		return 0
	}
	return binary.LittleEndian.Uint32(r.data[at:])
}

func (r *reader) u64(at uint64) uint64 {
	if at+8 > uint64(len(r.data)) {
		r.err = failf("read past the chunk")
		return 0
	}
	return binary.LittleEndian.Uint64(r.data[at:])
}

func (r *reader) u16(at uint64) uint16 {
	if at+2 > uint64(len(r.data)) {
		r.err = failf("read past the chunk")
		return 0
	}
	return binary.LittleEndian.Uint16(r.data[at:])
}

func (r *reader) f32(at uint64) float32 { return math.Float32frombits(r.u32(at)) }

func (r *reader) vec(at uint64) props.Vec { return props.Vec{r.f32(at), r.f32(at + 4), r.f32(at + 8)} }

func (r *reader) byteAt(at uint64) byte {
	if at >= uint64(len(r.data)) {
		r.err = failf("read past the chunk")
		return 0
	}
	return r.data[at]
}

// ParseChunk is the shapes of a collision chunk that stop the category: the meshes and the polytopes. A mesh has
// only its triangles that stop the category, in chunk order, each with vertex numbers into the mesh's kept
// vertices (wings too, -1: none). A polytope has its mask, centroid, vertices, planes, faces and half edges.
// Beside them come the triangles whose mask is OutOfWorld alone, whatever the category.
func ParseChunk(data []byte, category int) (meshes, hulls []props.Shape, outOfWorld []props.Triangle, err error) {
	r := &reader{data: data}
	var counts [4]uint32
	var offsets [4]uint64
	for k := range counts {
		counts[k] = r.u32(uint64(4 * k))
		offsets[k] = r.u64(uint64(16 + 8*k))
	}
	if r.err != nil {
		return nil, nil, nil, r.err
	}
	for number := uint64(0); number < uint64(counts[2]); number++ {
		h, read, err := r.polytope(offsets[2]+88*number, category)
		if err != nil {
			return nil, nil, nil, err
		}
		if read && h.Mask&category != 0 {
			hulls = append(hulls, h)
		}
		if read && h.Mask == OutOfWorld {
			outOfWorld = append(outOfWorld, props.ShapeTriangles(h)...)
		}
	}
	for mesh := uint64(0); mesh < uint64(counts[3]); mesh++ {
		m, out, err := r.mesh(offsets[3]+56*mesh, category)
		if err != nil {
			return nil, nil, nil, err
		}
		meshes = append(meshes, m)
		outOfWorld = append(outOfWorld, out...)
	}
	return meshes, hulls, outOfWorld, nil
}

// polytope reads a polytope; false when its mask neither meets the category nor is OutOfWorld alone.
func (r *reader) polytope(base uint64, category int) (props.Shape, bool, error) {
	verts, planes, edges, faces := r.u64(base), r.u64(base+8), r.u64(base+16), r.u64(base+24)
	centroid := r.vec(base + 32)
	vertCount, faceCount, edgeCount := r.u32(base+44), r.u32(base+48), r.u32(base+52)
	mask := int(r.u16(base + 76))
	if r.err != nil {
		return props.Shape{}, false, r.err
	}
	if mask&category == 0 && mask != OutOfWorld {
		return props.Shape{}, false, nil
	}
	h := props.Shape{Kind: props.Hull, Mask: mask, Centroid: centroid}
	for n := uint64(0); n < uint64(vertCount); n++ {
		h.Vertices = append(h.Vertices, r.vec(verts+12*n))
	}
	for n := uint64(0); n < uint64(edgeCount); n++ {
		at := edges + 4*n
		h.Half = append(h.Half, props.HalfEdge{Twin: int(int8(r.byteAt(at))), Origin: int(r.byteAt(at + 1)), Face: int(r.byteAt(at + 2)), Next: int(r.byteAt(at + 3))})
	}
	if r.err != nil {
		return props.Shape{}, false, r.err
	}
	if err := r.faceLoops(&h, faces, int(faceCount), int(edgeCount)); err != nil {
		return props.Shape{}, false, err
	}
	for n := uint64(0); n < uint64(faceCount); n++ {
		at := planes + 16*n
		h.Planes = append(h.Planes, [4]float32{r.f32(at), r.f32(at + 4), r.f32(at + 8), r.f32(at + 12)})
	}
	if r.err != nil {
		return props.Shape{}, false, r.err
	}
	return h, true, nil
}

// faceLoops reads the polytope's faces (the first half edge of each) and checks that each is a loop of its own half edges.
func (r *reader) faceLoops(h *props.Shape, faces uint64, faceCount, edgeCount int) error {
	for face := 0; face < faceCount; face++ {
		first := int(r.byteAt(faces + uint64(face)))
		edge := first
		for range edgeCount {
			if edge >= len(h.Half) {
				return failf("polytope face loop leaves its edges")
			}
			e := h.Half[edge]
			if e.Face != face {
				return failf("polytope face loop leaves its face")
			}
			edge = e.Next
			if edge == first {
				break
			}
		}
		h.Faces = append(h.Faces, first)
	}
	return nil
}

// mesh reads a mesh: its triangles that stop the category, with their vertices numbered anew in the order they are first met, and beside
// them its triangles of the mask OutOfWorld alone.
func (r *reader) mesh(base uint64, category int) (props.Shape, []props.Triangle, error) {
	nodes, verts, tris := r.u64(base), r.u64(base+8), r.u64(base+16)
	nodeCount, vertCount, triCount := uint64(r.u32(base+24)), uint64(r.u32(base+28)), uint64(r.u32(base+32))
	if r.err != nil {
		return props.Shape{}, nil, r.err
	}
	if verts+16*vertCount > uint64(len(r.data)) || tris+32*triCount > uint64(len(r.data)) ||
		nodes+32*nodeCount > uint64(len(r.data)) {
		return props.Shape{}, nil, failf("mesh runs past the chunk")
	}
	var outOfWorld []props.Triangle
	numbers := map[uint32]int32{}
	var order []uint32
	m := props.Shape{Kind: props.Mesh, Nodes: props.Nodes(r.data[nodes : nodes+32*nodeCount])}
	for n := uint64(0); n < triCount; n++ {
		at := tris + 32*n
		mask := r.u16(at + 28)
		if mask == OutOfWorld {
			limit := props.Triangle{Mask: OutOfWorld}
			for k, corner := range []*[3]float64{&limit.A, &limit.B, &limit.C} {
				number := uint64(r.u32(at + uint64(k)*4))
				if number >= vertCount {
					return props.Shape{}, nil, failf("triangle corner out of the mesh")
				}
				for axis, x := range r.vec(verts + number*16) {
					corner[axis] = float64(x)
				}
			}
			outOfWorld = append(outOfWorld, limit)
		}
		if int(mask)&category == 0 {
			continue
		}
		surface := r.u16(at + 26)
		raw := [6]int64{int64(r.u32(at)), int64(r.u32(at + 4)), int64(r.u32(at + 8)),
			int64(int32(r.u32(at + 12))), int64(int32(r.u32(at + 16))), int64(int32(r.u32(at + 20)))}
		var renamed [6]int32
		for k, vertex := range raw {
			if vertex < 0 || vertex >= int64(vertCount) {
				renamed[k] = -1
				continue
			}
			if _, seen := numbers[uint32(vertex)]; !seen {
				numbers[uint32(vertex)] = int32(len(numbers))
				order = append(order, uint32(vertex))
			}
			renamed[k] = numbers[uint32(vertex)]
		}
		if renamed[0] < 0 || renamed[1] < 0 || renamed[2] < 0 {
			return props.Shape{}, nil, failf("triangle corner out of the mesh")
		}
		m.Records = append(m.Records, props.Record{A: renamed[0], B: renamed[1], C: renamed[2],
			W0: renamed[3], W1: renamed[4], W2: renamed[5], Mask: mask, Surface: surface, Number: int32(n)})
	}
	for _, vertex := range order {
		m.Vertices = append(m.Vertices, r.vec(verts+16*uint64(vertex)))
	}
	if r.err != nil {
		return props.Shape{}, nil, r.err
	}
	return m, outOfWorld, nil
}
