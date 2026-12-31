// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"math"

	"openwatch/internal/game/props"
)

// HugeArea is the area in square metres above which a static triangle is one of a map's boundary slabs.
const HugeArea = 5000

// The names of the parts. The admin protocol gives them to its pages (docs/ADMIN-PROTOCOL.md, map.collision): they stay as they are.
const (
	PartWorld = "world" // mesh triangles that stop a mover and something else too
	PartHulls = "hulls" // the chunk's polytopes
	PartProps = "props" // the placed models
	// PartClip is the player clip: mesh triangles that stop a mover and nothing outside Mover and OutOfWorld (mask 0x1A), so only
	// characters meet them (docs/MAP-OBJECTS.md, "Kill volumes").
	PartClip  = "clip"
	PartShots = "shots" // mesh triangles that stop something, but no mover
	// PartHuge are the mesh triangles over HugeArea once more, beside the part they are in, so that a reader can hide them.
	PartHuge  = "huge"
	PartOutOf = "oow" // the out-of-world triangles
)

// partTitles are the parts in the order Parts answers them.
var partTitles = []struct{ name, title string }{
	{PartWorld, "Walls and floors"},
	{PartHulls, "Convex hulls"},
	{PartProps, "Placed props"},
	{PartClip, "Invisible walls"},
	{PartShots, "Shots-only collision"},
	{PartHuge, "Boundary slabs"},
	{PartOutOf, "Out-of-world solids"},
}

// Part is a named group of a map's collision triangles, for a reader that shows them.
type Part struct {
	Name, Title string
	Corners     []float32 // nine a triangle: x, y, z of each corner
}

// Triangles is how many triangles the part has.
func (p Part) Triangles() int { return len(p.Corners) / 9 }

// Parts is the cache's collision cut into its parts, the props of every game mode placed; a part with no triangle is left out, and so is
// a mesh triangle that stops nothing.
func (c *Cache) Parts() []Part {
	corners := map[string][]float32{}
	put := func(part string, t props.Triangle) {
		for _, p := range [3][3]float64{t.A, t.B, t.C} {
			corners[part] = append(corners[part], float32(p[0]), float32(p[1]), float32(p[2]))
		}
	}
	for _, mesh := range c.Meshes {
		for _, t := range props.ShapeTriangles(mesh) {
			if t.Mask == 0 {
				continue
			}
			put(meshPart(t.Mask), t)
			if triangleArea(t) > HugeArea {
				put(PartHuge, t)
			}
		}
	}
	for _, hull := range c.Hulls {
		for _, t := range props.ShapeTriangles(hull) {
			put(PartHulls, t)
		}
	}
	models := make([][]props.Triangle, len(c.Models))
	for i, shapes := range c.Models {
		for _, s := range shapes {
			models[i] = append(models[i], props.ShapeTriangles(s)...)
		}
	}
	for _, p := range c.Placements {
		place := func(corner [3]float64) [3]float64 { return props.Place(corner, p.Translation, p.Scale, p.Rotation) }
		for _, t := range models[p.Model] {
			put(PartProps, props.Triangle{A: place(t.A), B: place(t.B), C: place(t.C)})
		}
	}
	for _, t := range c.OutOfWorld {
		put(PartOutOf, t)
	}
	var out []Part
	for _, part := range partTitles {
		if len(corners[part.name]) > 0 {
			out = append(out, Part{Name: part.name, Title: part.title, Corners: corners[part.name]})
		}
	}
	return out
}

// meshPart is the part of a mesh triangle that stops something.
func meshPart(mask int) string {
	switch {
	case mask&Mover == 0:
		return PartShots
	case mask&^(Mover|OutOfWorld) == 0:
		return PartClip
	}
	return PartWorld
}

func triangleArea(t props.Triangle) float64 {
	n := triangleCross(t)
	return math.Sqrt(n[0]*n[0]+n[1]*n[1]+n[2]*n[2]) / 2
}

// triangleCross is the cross product of the triangle's edges from A: its normal, twice its area long.
func triangleCross(t props.Triangle) [3]float64 {
	u := [3]float64{t.B[0] - t.A[0], t.B[1] - t.A[1], t.B[2] - t.A[2]}
	v := [3]float64{t.C[0] - t.A[0], t.C[1] - t.A[1], t.C[2] - t.A[2]}
	return [3]float64{u[1]*v[2] - u[2]*v[1], u[2]*v[0] - u[0]*v[2], u[0]*v[1] - u[1]*v[0]}
}
