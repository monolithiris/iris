// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"

	"openwatch/internal/game/props"
)

// cacheMagic starts a cache file.
const cacheMagic = "OW174COL"

// CacheVersion is the version of the cache files: 2: props with their identifiers; 3: no client-only breakables;
// 4: the engine's shapes; 5: only the props' static shapes, at their nodes (props.AtNode); 6: the shots' triangles
// too; 7: the shapes zlib-compressed (xz before); 8: without the props the server breaks, which the match stands up itself; 9: the same
// layout, but the props read from the install, which gave 14 maps more of them; 10: the out-of-world triangles
// too (OutOfWorld), after the placements; 11: the static props' hull shapes for the shots too (props.Shots, after
// commit 2eb49aad); 12: the meshes' BVH nodes and each triangle's number in its mesh, the order
// the sweeps walk them (contacts.MeshShape.Walk, after glorp-doom's); 13: the props' hulls on their bones as the skeleton chunk
// parents them (props.structured.nodes: Eichenwalde's gate, PR #395).
// A file of another version is rebuilt, never read.
const CacheVersion = 13

// What the reader takes at most. The caches are built from build 1.74.0.0.104319's install alone: of its 94 maps the
// largest packs 36,921,035 bytes of shapes (0x0800000000000756) under a header of at most 266 bytes, and no coordinate
// of a point a map's shapes reach, its props placed for every game mode, is beyond 1,223 m either way. A file over
// these limits is refused before it is unpacked further.
const (
	maxPayload = 64 << 20 // bytes of shapes, 1.8 times the largest map's
	maxHeader  = 64 << 10 // bytes of the JSON header
	// maxFile is the largest a cache with those can be: the shapes stored uncompressed, 5 bytes of zlib framing per
	// 65,535 of them.
	maxFile = 16 + maxHeader + maxPayload + 8<<10
	// MaxCoordinate is how far, in metres, a coordinate of a cache's point may be from 0 either way: beyond 16,384 m
	// a float32, in which the engine keeps positions, no longer holds the mover's 1/1024 m grid.
	MaxCoordinate = 16384.0
)

// Placement is a prop's place in a map: the model (an index of the cache's models), the group (0, or k when only
// the game modes that list the header's k-th identifier have it) and the placeable's frame.
type Placement struct {
	Model              int
	Group              int
	Translation, Scale props.Vec
	Rotation           props.Quat
}

// Header is the JSON header of a cache file. Extra holds what the build adds about its source (the map, chunk and
// content key, the number of props).
type Header struct {
	Name        string
	Meshes      [][2]int
	Hulls       int
	Models      int
	Placements  int
	Triangles   int
	OutOfWorld  int
	Identifiers []string
	Extra       map[string]any
}

func (h Header) marshal() ([]byte, error) {
	m := map[string]any{}
	for k, v := range h.Extra {
		m[k] = v
	}
	m["name"], m["meshes"], m["hulls"], m["models"] = h.Name, h.Meshes, h.Hulls, h.Models
	m["placements"], m["triangles"], m["identifiers"] = h.Placements, h.Triangles, h.Identifiers
	m["out_of_world"] = h.OutOfWorld
	return json.Marshal(m)
}

// Cache is a map's shapes as a cache file keeps them.
type Cache struct {
	Header     Header
	Meshes     []props.Shape
	Hulls      []props.Shape
	Models     [][]props.Shape
	Placements []Placement
	OutOfWorld []props.Triangle // the triangles whose mask is OutOfWorld alone (Solids)
}

type writer struct{ buf bytes.Buffer }

func (w *writer) put(v any) { _ = binary.Write(&w.buf, binary.LittleEndian, v) }

func (w *writer) floats(values ...float32) {
	for _, v := range values {
		w.put(math.Float32bits(v))
	}
}

func (w *writer) mesh(vertices []props.Vec, records []props.Record, nodes []props.Node) {
	for _, v := range vertices {
		w.floats(v[0], v[1], v[2])
	}
	for _, r := range records {
		w.put([6]int32{r.A, r.B, r.C, r.W0, r.W1, r.W2})
	}
	for _, r := range records {
		w.put(r.Mask)
	}
	for _, r := range records {
		w.put(r.Surface)
	}
	for _, r := range records {
		w.put(r.Number)
	}
	w.put(uint32(len(nodes)))
	for _, n := range nodes {
		w.put(n.Next)
		w.put([2]uint8{n.Axis, n.Count})
	}
}

func (w *writer) hull(s props.Shape) {
	w.put([4]uint16{uint16(s.Mask), uint16(len(s.Vertices)), uint16(len(s.Planes)), uint16(len(s.Half))})
	w.floats(s.Centroid[0], s.Centroid[1], s.Centroid[2])
	for _, p := range s.Vertices {
		w.floats(p[0], p[1], p[2])
	}
	for _, p := range s.Planes {
		w.floats(p[0], p[1], p[2], p[3])
	}
	for _, f := range s.Faces {
		w.buf.WriteByte(byte(f))
	}
	for _, e := range s.Half {
		w.buf.Write([]byte{byte(int8(e.Twin)), byte(e.Origin), byte(e.Face), byte(e.Next)})
	}
}

// Pack is the cache file: magic, version, a JSON header and the zlib-compressed shapes: the chunk's meshes (vertices
// f32 x, y, z; triangles i32 corners and wings; u16 masks; u16 surfaces), its polytopes, the props' models (their
// shapes one after another), the placements (u32 model, u16 group, then the translation, scale and rotation as f32), and last the
// out-of-world triangles, nine f32 each.
func Pack(name string, meshes, hulls []props.Shape, source map[string]any, models [][]props.Shape, placements []Placement,
	identifiers []uint64, outOfWorld []props.Triangle) ([]byte, error) {
	var w writer
	header := Header{Name: name, Hulls: len(hulls), Models: len(models), Placements: len(placements), OutOfWorld: len(outOfWorld), Extra: source}
	for _, m := range meshes {
		w.mesh(m.Vertices, m.Records, m.Nodes)
		header.Meshes = append(header.Meshes, [2]int{len(m.Vertices), len(m.Records)})
		header.Triangles += len(m.Records)
	}
	if header.Meshes == nil {
		header.Meshes = [][2]int{}
	}
	for _, h := range hulls {
		w.hull(h)
	}
	for _, shapes := range models {
		w.model(shapes)
	}
	for _, p := range placements {
		w.put(uint32(p.Model))
		w.put(uint16(p.Group))
		w.floats(p.Translation[0], p.Translation[1], p.Translation[2], p.Scale[0], p.Scale[1], p.Scale[2],
			p.Rotation[0], p.Rotation[1], p.Rotation[2], p.Rotation[3])
	}
	for _, t := range outOfWorld {
		for _, p := range [3][3]float64{t.A, t.B, t.C} {
			w.floats(float32(p[0]), float32(p[1]), float32(p[2]))
		}
	}
	header.Identifiers = []string{}
	for _, id := range identifiers {
		header.Identifiers = append(header.Identifiers, fmt.Sprintf("0x%016X", id))
	}
	packed, err := compress(w.buf.Bytes())
	if err != nil {
		return nil, err
	}
	text, err := header.marshal()
	if err != nil {
		return nil, err
	}
	out := append([]byte(cacheMagic), 0, 0, 0, 0, 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(out[8:], CacheVersion)
	binary.LittleEndian.PutUint32(out[12:], uint32(len(text)))
	out = append(out, text...)
	return append(out, packed...), nil
}

// model writes a model's shapes: their count, then each with its kind.
func (w *writer) model(shapes []props.Shape) {
	w.put(uint16(len(shapes)))
	for _, s := range shapes {
		switch s.Kind {
		case props.Mesh:
			w.put(uint8(3))
			w.put(uint16(s.Mask))
			w.put(uint32(len(s.Vertices)))
			w.put(uint32(len(s.Records)))
			w.mesh(s.Vertices, s.Records, s.Nodes)
		case props.Hull:
			w.put(uint8(2))
			w.hull(s)
		case props.Capsule:
			w.put(uint8(1))
			w.put(uint16(s.Mask))
			w.floats(s.A[0], s.A[1], s.A[2], s.B[0], s.B[1], s.B[2], s.Radius)
		default:
			w.put(uint8(0))
			w.put(uint16(s.Mask))
			w.floats(s.Centre[0], s.Centre[1], s.Centre[2], s.Radius)
		}
	}
}

// compress is the payload zlib-compressed (its Adler-32 checks what Unpack reads back).
func compress(payload []byte) ([]byte, error) {
	var packed bytes.Buffer
	zw := zlib.NewWriter(&packed)
	if _, err := zw.Write(payload); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return packed.Bytes(), nil
}

// CacheVersionOf is the version of a cache file, false when it is not one.
func CacheVersionOf(path string) (int, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	head := make([]byte, 12)
	if _, err := io.ReadFull(f, head); err != nil || string(head[:8]) != cacheMagic {
		return 0, false
	}
	return int(binary.LittleEndian.Uint32(head[8:])), true
}

type packedReader struct {
	data []byte
	at   int
	err  error
}

func (r *packedReader) take(n int) []byte {
	if r.err != nil || n < 0 || r.at+n > len(r.data) {
		if r.err == nil {
			r.err = failf("the cache ends early")
		}
		return make([]byte, max(n, 0))
	}
	b := r.data[r.at : r.at+n]
	r.at += n
	return b
}

// need reports whether n more bytes of shapes are there; when they are not, the reader stops with an error naming
// what needed them, before anything is made for it.
func (r *packedReader) need(n int64, format string, args ...any) bool {
	if r.err != nil {
		return false
	}
	if n < 0 || n > int64(len(r.data)-r.at) {
		r.err = failf("%s would run past the cache's shapes", fmt.Sprintf(format, args...))
		return false
	}
	return true
}

func (r *packedReader) u8() uint8   { return r.take(1)[0] }
func (r *packedReader) u16() uint16 { return binary.LittleEndian.Uint16(r.take(2)) }
func (r *packedReader) u32() uint32 { return binary.LittleEndian.Uint32(r.take(4)) }
func (r *packedReader) f32() float32 {
	return math.Float32frombits(r.u32())
}

func (r *packedReader) vec() props.Vec { return props.Vec{r.f32(), r.f32(), r.f32()} }

func (r *packedReader) mesh(vertexCount, triangleCount int) ([]props.Vec, []props.Record, []props.Node) {
	if !r.need(12*int64(vertexCount)+32*int64(triangleCount)+4, "a mesh of %d vertices and %d triangles", vertexCount, triangleCount) {
		return nil, nil, nil
	}
	vertices := make([]props.Vec, 0, vertexCount)
	for k := 0; k < vertexCount && r.err == nil; k++ {
		vertices = append(vertices, r.vec())
	}
	records := make([]props.Record, triangleCount)
	for k := range records {
		if r.err != nil {
			break
		}
		records[k] = props.Record{A: int32(r.u32()), B: int32(r.u32()), C: int32(r.u32()), W0: int32(r.u32()), W1: int32(r.u32()), W2: int32(r.u32())}
	}
	for k := range records {
		records[k].Mask = r.u16()
	}
	for k := range records {
		records[k].Surface = r.u16()
	}
	for k := range records {
		records[k].Number = int32(r.u32())
	}
	count := int64(r.u32())
	if !r.need(6*count, "a mesh's %d BVH nodes", count) {
		return nil, nil, nil
	}
	nodes := make([]props.Node, count)
	for k := range nodes {
		nodes[k] = props.Node{Next: int32(r.u32()), Axis: r.u8(), Count: r.u8()}
	}
	return vertices, records, nodes
}

func (r *packedReader) hull() props.Shape {
	h := props.Shape{Kind: props.Hull, Mask: int(r.u16())}
	vertCount, faceCount, edgeCount := int(r.u16()), int(r.u16()), int(r.u16())
	if !r.need(12+12*int64(vertCount)+17*int64(faceCount)+4*int64(edgeCount), "a polytope of %d vertices, %d faces and %d half edges",
		vertCount, faceCount, edgeCount) {
		return h
	}
	h.Centroid = r.vec()
	for k := 0; k < vertCount && r.err == nil; k++ {
		h.Vertices = append(h.Vertices, r.vec())
	}
	for k := 0; k < faceCount && r.err == nil; k++ {
		h.Planes = append(h.Planes, [4]float32{r.f32(), r.f32(), r.f32(), r.f32()})
	}
	for _, b := range r.take(faceCount) {
		h.Faces = append(h.Faces, int(b))
	}
	for k := 0; k < edgeCount && r.err == nil; k++ {
		e := r.take(4)
		h.Half = append(h.Half, props.HalfEdge{Twin: int(int8(e[0])), Origin: int(e[1]), Face: int(e[2]), Next: int(e[3])})
	}
	return h
}

// cacheHeader is the JSON header of a cache file as Unpack reads it.
type cacheHeader struct {
	Name        string   `json:"name"`
	Meshes      [][2]int `json:"meshes"`
	Hulls       int      `json:"hulls"`
	Models      int      `json:"models"`
	Placements  int      `json:"placements"`
	Triangles   int      `json:"triangles"`
	OutOfWorld  int      `json:"out_of_world"`
	Identifiers []string `json:"identifiers"`
}

// check refuses a header whose counts cannot be its shapes': below zero, over what the reader takes, or a triangle
// count that is not its meshes'; and an identifier that is not 0x and hexadecimal digits.
func (h *cacheHeader) check() error {
	triangles := 0
	for i, m := range h.Meshes {
		if m[0] < 0 || m[1] < 0 || m[0] > maxPayload || m[1] > maxPayload {
			return failf("the cache header: mesh %d of %d vertices and %d triangles", i, m[0], m[1])
		}
		triangles += m[1]
	}
	if triangles != h.Triangles {
		return failf("the cache header counts %d triangles, its meshes %d", h.Triangles, triangles)
	}
	for _, count := range []struct {
		what string
		n    int
	}{{"polytopes", h.Hulls}, {"models", h.Models}, {"placements", h.Placements}, {"out-of-world triangles", h.OutOfWorld}} {
		if count.n < 0 || count.n > maxPayload {
			return failf("the cache header: %d %s", count.n, count.what)
		}
	}
	for i, text := range h.Identifiers {
		if _, ok := parseIdentifier(text); !ok {
			return failf("the cache header: identifier %d is %q", i, text)
		}
	}
	return nil
}

// parseIdentifier is an identifier as the header writes it: 0x and at most 16 hexadecimal digits.
func parseIdentifier(text string) (uint64, bool) {
	digits, ok := strings.CutPrefix(text, "0x")
	if !ok || digits == "" || len(digits) > 16 {
		return 0, false
	}
	id, err := strconv.ParseUint(digits, 16, 64)
	return id, err == nil
}

// inflate is the shapes of a cache's zlib stream: at most maxPayload bytes, with nothing after the stream.
func inflate(packed []byte) ([]byte, error) {
	src := bytes.NewReader(packed)
	zr, err := zlib.NewReader(src)
	if err != nil {
		return nil, failf("the cache payload: %v", err)
	}
	payload, err := io.ReadAll(io.LimitReader(zr, maxPayload+1))
	if err != nil {
		return nil, failf("the cache payload: %v", err)
	}
	if len(payload) > maxPayload {
		return nil, failf("the cache's shapes are over %d bytes", maxPayload)
	}
	if src.Len() != 0 {
		return nil, failf("%d bytes follow the cache's shapes", src.Len())
	}
	return payload, nil
}

// Unpack is a cache file's contents. It refuses, with an error, a file over the reader's limits and one whose
// contents do not hold together (Cache.check), so that the world build can trust what it accepts.
func Unpack(blob []byte) (*Cache, error) {
	if len(blob) < 16 || string(blob[:8]) != cacheMagic {
		return nil, failf("not a collision cache file")
	}
	version, length := int(binary.LittleEndian.Uint32(blob[8:])), int(binary.LittleEndian.Uint32(blob[12:]))
	if version != CacheVersion {
		return nil, failf("cache version %d, this server reads %d", version, CacheVersion)
	}
	if length > maxHeader {
		return nil, failf("a cache header of %d bytes, over %d", length, maxHeader)
	}
	if 16+length > len(blob) {
		return nil, failf("the cache header runs past the file")
	}
	var raw cacheHeader
	if err := json.Unmarshal(blob[16:16+length], &raw); err != nil {
		return nil, failf("the cache header: %v", err)
	}
	if err := raw.check(); err != nil {
		return nil, err
	}
	payload, err := inflate(blob[16+length:])
	if err != nil {
		return nil, err
	}
	c := &Cache{Header: Header{Name: raw.Name, Meshes: raw.Meshes, Hulls: raw.Hulls, Models: raw.Models,
		Placements: raw.Placements, Triangles: raw.Triangles, OutOfWorld: raw.OutOfWorld, Identifiers: raw.Identifiers}}
	r := &packedReader{data: payload}
	for _, m := range raw.Meshes {
		v, rec, nodes := r.mesh(m[0], m[1])
		c.Meshes = append(c.Meshes, props.Shape{Kind: props.Mesh, Vertices: v, Records: rec, Nodes: nodes})
	}
	for k := 0; k < raw.Hulls && r.err == nil; k++ {
		c.Hulls = append(c.Hulls, r.hull())
	}
	for k := 0; k < raw.Models && r.err == nil; k++ {
		c.Models = append(c.Models, r.model())
	}
	for k := 0; k < raw.Placements && r.need(46, "placement %d", k); k++ {
		p := Placement{Model: int(r.u32()), Group: int(r.u16())}
		p.Translation, p.Scale = r.vec(), r.vec()
		p.Rotation = props.Quat{r.f32(), r.f32(), r.f32(), r.f32()}
		c.Placements = append(c.Placements, p)
	}
	for k := 0; k < raw.OutOfWorld && r.need(36, "out-of-world triangle %d", k); k++ {
		t := props.Triangle{Mask: OutOfWorld}
		for _, corner := range []*[3]float64{&t.A, &t.B, &t.C} {
			*corner = [3]float64{float64(r.f32()), float64(r.f32()), float64(r.f32())}
		}
		c.OutOfWorld = append(c.OutOfWorld, t)
	}
	if r.err == nil && r.at != len(payload) {
		r.err = failf("%d bytes of shapes are left after the out-of-world triangles", len(payload)-r.at)
	}
	if r.err != nil {
		return nil, r.err
	}
	if err := c.check(); err != nil {
		return nil, err
	}
	return c, nil
}

// model reads a model's shapes.
func (r *packedReader) model() []props.Shape {
	var shapes []props.Shape
	for n, count := 0, int(r.u16()); n < count && r.err == nil; n++ {
		switch kind := r.u8(); kind {
		case 3:
			mask, vertexCount, triangleCount := r.u16(), int(r.u32()), int(r.u32())
			v, rec, nodes := r.mesh(vertexCount, triangleCount)
			shapes = append(shapes, props.Shape{Kind: props.Mesh, Mask: int(mask), Vertices: v, Records: rec, Nodes: nodes})
		case 2:
			shapes = append(shapes, r.hull())
		case 1:
			mask := r.u16()
			shapes = append(shapes, props.Shape{Kind: props.Capsule, Mask: int(mask), A: r.vec(), B: r.vec(), Radius: r.f32()})
		case 0:
			mask := r.u16()
			shapes = append(shapes, props.Shape{Kind: props.Sphere, Mask: int(mask), Centre: r.vec(), Radius: r.f32()})
		default:
			if r.err == nil {
				r.err = failf("a model shape of kind %d", kind)
			}
		}
	}
	return shapes
}
