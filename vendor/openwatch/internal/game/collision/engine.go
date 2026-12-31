// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"io"
	"os"
	"strconv"
	"strings"

	"openwatch/internal/game/contacts"
	"openwatch/internal/game/props"
)

func scaled(points []props.Vec, scale props.Vec) []contacts.V3 {
	out := make([]contacts.V3, len(points))
	for i, p := range points {
		out[i] = scaledPoint(p, scale)
	}
	return out
}

func scaledPoint(p, scale props.Vec) contacts.V3 {
	return contacts.V3{float32(float64(p[0]) * float64(scale[0])), float32(float64(p[1]) * float64(scale[1])), float32(float64(p[2]) * float64(scale[2]))}
}

func vecs(points []props.Vec) []contacts.V3 {
	out := make([]contacts.V3, len(points))
	for i, p := range points {
		out[i] = contacts.V3(p)
	}
	return out
}

func meshRecords(records []props.Record) []contacts.MeshRecord {
	out := make([]contacts.MeshRecord, len(records))
	for i, r := range records {
		out[i] = contacts.MeshRecord{A: r.A, B: r.B, C: r.C, W0: r.W0, W1: r.W1, W2: r.W2, Mask: r.Mask, Surface: r.Surface,
			Number: r.Number}
	}
	return out
}

// walked is the mesh with its BVH nodes, which give the sweeps' walk order (glorp-doom's).
func walked(m *contacts.MeshShape, nodes []props.Node) *contacts.MeshShape {
	if len(nodes) == 0 {
		return m
	}
	m.Walk = make([]contacts.MeshNode, len(nodes))
	for i, n := range nodes {
		m.Walk[i] = contacts.MeshNode{Next: n.Next, Axis: n.Axis, Count: n.Count}
	}
	return m
}

func hullOf(s props.Shape, centroid contacts.V3, points []contacts.V3, planes [][4]float32) *contacts.Hull {
	h := &contacts.Hull{Centroid: centroid, Vertices: points, Planes: planes, Faces: s.Faces, Mask: s.Mask}
	for _, e := range s.Half {
		h.Edges = append(h.Edges, contacts.HalfEdge{Twin: e.Twin, Origin: e.Origin, Face: e.Face, Next: e.Next})
	}
	return h
}

// EngineShape is a model shape (props.ModelShapes) as the engine's geometry, times the placeable's scale: a
// mesh's corners as its fetch multiplies them; polytopes, capsules and spheres scaled the same
// way, plane offsets and radii by the scale (unverified: every placeable seen has a uniform scale).
func EngineShape(s props.Shape, scale props.Vec) contacts.Geometry {
	one := scale == props.Vec{1, 1, 1}
	switch s.Kind {
	case props.Mesh:
		if one {
			return walked(contacts.NewMeshShape(vecs(s.Vertices), meshRecords(s.Records), s.Mask, nil, contacts.V3{1, 1, 1}), s.Nodes)
		}
		return walked(contacts.NewMeshShape(scaled(s.Vertices, scale), meshRecords(s.Records), s.Mask, vecs(s.Vertices), contacts.V3(scale)), s.Nodes)
	case props.Hull:
		centroid, points, planes := contacts.V3(s.Centroid), vecs(s.Vertices), s.Planes
		if !one {
			centroid, points = scaledPoint(s.Centroid, scale), scaled(s.Vertices, scale)
			planes = make([][4]float32, len(s.Planes))
			for i, p := range s.Planes {
				planes[i] = [4]float32{p[0], p[1], p[2], float32(float64(p[3]) * float64(scale[0]))}
			}
		}
		return hullOf(s, centroid, points, planes)
	case props.Capsule:
		a, b, radius := contacts.V3(s.A), contacts.V3(s.B), s.Radius
		if !one {
			a, b, radius = scaledPoint(s.A, scale), scaledPoint(s.B, scale), float32(float64(s.Radius)*float64(scale[0]))
		}
		return &contacts.Capsule{A: a, B: b, Radius: radius, Mask: s.Mask}
	}
	centre, radius := contacts.V3(s.Centre), s.Radius
	if !one {
		centre, radius = scaledPoint(s.Centre, scale), float32(float64(s.Radius)*float64(scale[0]))
	}
	return &contacts.Sphere{Centre: centre, Radius: radius, Mask: s.Mask}
}

// groupSet is the placement groups a game mode keeps: 0, and the k-th of the header's identifiers it lists.
func (c *Cache) groupSet(identifiers map[uint64]bool) map[int]bool {
	groups := map[int]bool{0: true}
	for k, text := range c.Header.Identifiers {
		if id, err := strconv.ParseUint(strings.TrimPrefix(text, "0x"), 16, 64); err == nil && identifiers[id] {
			groups[k+1] = true
		}
	}
	return groups
}

// EngineWorld is the map's shapes in the order the world made them (unverified: the chunk's polytopes, its meshes,
// then the props in placeable order), the props kept when their group is.
func (c *Cache) EngineWorld(groups map[int]bool) *contacts.StaticWorld {
	var shapes []*contacts.StaticShape
	for _, h := range c.Hulls {
		hull := hullOf(h, contacts.V3(h.Centroid), vecs(h.Vertices), h.Planes)
		shapes = append(shapes, contacts.NewStaticShape(hull, nil, len(shapes)))
	}
	for _, m := range c.Meshes {
		var records []props.Record // the triangles a body meets; the shots' alone stay out of the engine
		for _, r := range m.Records {
			if int(r.Mask)&Mover != 0 {
				records = append(records, r)
			}
		}
		mesh := walked(contacts.NewMeshShape(vecs(m.Vertices), meshRecords(records), 0xFFFF, nil, contacts.V3{1, 1, 1}), m.Nodes)
		shapes = append(shapes, contacts.NewStaticShape(mesh, nil, len(shapes)))
	}
	type madeKey struct {
		model, k int
		scale    props.Vec
	}
	made := map[madeKey]contacts.Geometry{}
	for _, p := range c.Placements {
		if !groups[p.Group] {
			continue
		}
		frame := &contacts.Body{T: contacts.V3(p.Translation), Q: contacts.BodyTurn(contacts.Quat(p.Rotation))}
		for k, shape := range c.Models[p.Model] {
			key := madeKey{p.Model, k, p.Scale}
			if made[key] == nil {
				made[key] = EngineShape(shape, p.Scale)
			}
			shapes = append(shapes, contacts.NewStaticShape(made[key], frame, len(shapes)))
		}
	}
	return contacts.NewStaticWorld(shapes)
}

// ProbeTriangles are the triangles of the ground probe: the triangles, their masks and their surfaces.
func (c *Cache) ProbeTriangles(groups map[int]bool) (triangles []Triangle9, masks, surfaces []uint16) {
	add := func(a, b, d [3]float64, mask uint16, surface uint16) {
		triangles = append(triangles, Triangle9{a[0], a[1], a[2], b[0], b[1], b[2], d[0], d[1], d[2]})
		masks = append(masks, mask)
		surfaces = append(surfaces, surface)
	}
	wide := func(v props.Vec) [3]float64 { return [3]float64{float64(v[0]), float64(v[1]), float64(v[2])} }
	for _, m := range c.Meshes {
		for _, r := range m.Records {
			add(wide(m.Vertices[r.A]), wide(m.Vertices[r.B]), wide(m.Vertices[r.C]), r.Mask, r.Surface)
		}
	}
	for _, h := range c.Hulls {
		for _, t := range props.ShapeTriangles(h) {
			add(t.A, t.B, t.C, uint16(t.Mask), 0)
		}
	}
	shapes := map[int][]props.Triangle{}
	for _, p := range c.Placements {
		if !groups[p.Group] {
			continue
		}
		tris, ok := shapes[p.Model]
		if !ok {
			for _, s := range c.Models[p.Model] {
				tris = append(tris, props.ShapeTriangles(s)...)
			}
			shapes[p.Model] = tris
		}
		for _, t := range tris {
			add(props.Place(t.A, p.Translation, p.Scale, p.Rotation), props.Place(t.B, p.Translation, p.Scale, p.Rotation),
				props.Place(t.C, p.Translation, p.Scale, p.Rotation), uint16(t.Mask), 0)
		}
	}
	return triangles, masks, surfaces
}

// World is the cache's world for a game mode that keeps these placeable identifiers.
func (c *Cache) World(identifiers map[uint64]bool) *World {
	groups := c.groupSet(identifiers)
	triangles, masks, surfaces := c.ProbeTriangles(groups)
	w := NewWorld(triangles, masks, surfaces, c.Header.Name, c.EngineWorld(groups))
	w.solids = Solids(c.OutOfWorld)
	return w
}

// LoadWorld is a cache file's world for a game mode that keeps these placeable identifiers.
func LoadWorld(path string, identifiers map[uint64]bool) (*World, error) {
	c, err := readCache(path)
	if err != nil {
		return nil, err
	}
	return c.World(identifiers), nil
}

// readCache is a cache file's contents (Unpack); a file larger than any cache can be is refused before it is read.
func readCache(path string) (*Cache, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > maxFile {
		return nil, failf("a cache file of %d bytes, over %d", info.Size(), maxFile)
	}
	blob, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return nil, err
	}
	return Unpack(blob)
}

// ObjectObstacles are a map object's model shapes (Library.ObjectShapes) put where the object stands, as obstacles a body meets
// while the object is switched on (contacts.Obstacle.Shape). number is the object's place among the objects: the shapes' order.
func ObjectObstacles(shapes []props.Shape, translation, scale props.Vec, rotation props.Quat, number int) []contacts.Obstacle {
	return PlacedObstacles(ObjectGeometries(shapes, scale), translation, rotation, number)
}

// ObjectGeometries are a model's shapes as the engine's geometries in the model's own frame (EngineShape). They do not depend on
// where the object stands, so an object that moves keeps them and only places them again (PlacedObstacles): a mesh's box tree
// took a quarter of the server's time when the payload's was built again for every command of every tick (live profile
// 2026-11-05).
func ObjectGeometries(shapes []props.Shape, scale props.Vec) []contacts.Geometry {
	out := make([]contacts.Geometry, len(shapes))
	for k, shape := range shapes {
		out[k] = EngineShape(shape, scale)
	}
	return out
}

// PlacedObstacles is ObjectObstacles of geometries already made (ObjectGeometries); the geometries are shared, as the map's are.
func PlacedObstacles(geometries []contacts.Geometry, translation props.Vec, rotation props.Quat, number int) []contacts.Obstacle {
	frame := &contacts.Body{T: contacts.V3(translation), Q: contacts.BodyTurn(contacts.Quat(rotation))}
	out := make([]contacts.Obstacle, len(geometries))
	for k, g := range geometries {
		out[k] = contacts.Obstacle{Shape: contacts.NewObstacleShape(g, frame, 1<<29+number*16+k)}
	}
	return out
}
