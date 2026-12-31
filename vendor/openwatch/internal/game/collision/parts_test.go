// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"slices"
	"testing"

	"openwatch/internal/game/props"
)

func box(x, width, depth float32, mask int) props.Shape {
	return props.BoxMesh(props.Vec{x, 0, 0}, props.Vec{x + width, 1, depth}, mask)
}

// Catches: a triangle in the wrong part, a part out of order, a boundary slab that is missing from its own part.
// Oracle: the masks and sizes the test gives the boxes.
func TestThePartsOfACache(t *testing.T) {
	c := &Cache{
		Meshes: []props.Shape{box(0, 1, 1, Shots), box(0, 1, 1, Mover|OutOfWorld), box(0, 1, 1, Mover|Shots), box(0, 200, 200, Mover|Shots), box(0, 200, 200, 0)},
		Models: [][]props.Shape{{box(0, 1, 1, Mover)}},
		Placements: []Placement{
			{Translation: props.Vec{10, 0, 0}, Scale: props.Vec{1, 1, 1}, Rotation: props.Quat{0, 0, 0, 1}},
			{Group: 1, Translation: props.Vec{20, 0, 0}, Scale: props.Vec{1, 1, 1}, Rotation: props.Quat{0, 0, 0, 1}},
		},
		OutOfWorld: props.ShapeTriangles(box(0, 1, 1, OutOfWorld)),
	}
	got := map[string]int{}
	var names []string
	for _, p := range c.Parts() {
		names = append(names, p.Name)
		got[p.Name] = p.Triangles()
		if p.Name == PartProps && (slices.Max(p.Corners) != 21 || p.Corners[0] < 10) {
			t.Errorf("the props reach from %v to %v, want them placed at 10 and 20", p.Corners[0], slices.Max(p.Corners))
		}
	}
	// a box has 12 triangles; of the slab's only the top and the underside are over HugeArea
	if want := []string{PartWorld, PartProps, PartClip, PartShots, PartHuge, PartOutOf}; !slices.Equal(names, want) {
		t.Fatalf("parts %v, want %v", names, want)
	}
	for name, want := range map[string]int{PartWorld: 24, PartProps: 24, PartClip: 12, PartShots: 12, PartHuge: 4, PartOutOf: 12} {
		if got[name] != want {
			t.Errorf("part %s has %d triangles, want %d", name, got[name], want)
		}
	}
}

// Catches: an open piece taken for a solid, two pieces taken for one, a point on a face taken for outside.
// Oracle: the boxes' own corners.
func TestTheSolidsAreTheClosedPieces(t *testing.T) {
	open := props.ShapeTriangles(box(0, 1, 1, OutOfWorld))[1:]
	near, far := props.ShapeTriangles(box(5, 2, 2, OutOfWorld)), props.ShapeTriangles(box(9, 2, 2, OutOfWorld))
	solids := Solids(slices.Concat(open, far, near))
	if len(solids) != 2 || solids[0].Min[0] != 9 || solids[1].Min[0] != 5 || solids[1].Max != [3]float64{7, 1, 2} {
		t.Fatalf("solids %v, want the boxes at 9 and at 5", solids)
	}
	w := &World{worldData: &worldData{solids: solids}}
	for x, want := range map[float64]bool{0.5: false, 5: true, 6: true, 8: false, 10: true} {
		if _, in := w.OutOfWorld([3]float64{x, 0.5, 1}); in != want {
			t.Errorf("x %v in a solid: %v, want %v", x, in, want)
		}
	}
	if _, in := (*World)(nil).OutOfWorld([3]float64{}); in {
		t.Error("a nil world has a solid")
	}
}
