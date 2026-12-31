// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import "testing"

func TestMeshContactRegatherKeepsCachesByTriangle(t *testing.T) {
	vertices := []V3{{0, 0, 0}, {0, 0, 1}, {1, 0, 0}, {1, 0, 1}, {2, 0, 0}}
	triangles := []MeshRecord{
		{A: 0, B: 1, C: 2, Mask: 1},
		{A: 1, B: 3, C: 2, Mask: 1},
		{A: 2, B: 3, C: 4, Mask: 1},
	}
	mesh := NewMeshShape(vertices, triangles, 1, nil, V3{1, 1, 1})
	c := NewMeshContact(NewStaticShape(mesh, nil, 0), 1)
	c.gather(V3{.15, -.1, .2}, V3{.75, .1, .8})
	if len(c.candidates) != 2 || c.candidates[0].number != 0 || c.candidates[1].number != 1 {
		t.Fatalf("initial candidates = %v, want triangles 0 and 1", c.candidates)
	}
	cache := Cache{A: [4]int{1, 255, 255, 255}}
	c.candidates[1].cache, c.candidates[1].memoed = cache, true
	c.gather(V3{.78, -.1, .6}, V3{1.7, .1, .8})
	if len(c.candidates) != 2 || c.candidates[0].number != 1 || c.candidates[1].number != 2 {
		t.Fatalf("regathered candidates = %v, want triangles 1 and 2", c.candidates)
	}
	if got := c.candidates[0]; got.cache != cache || got.memoed {
		t.Errorf("kept triangle cache = %v and memoed = %t, want %v and false", got.cache, got.memoed, cache)
	}
	if got := c.candidates[1].cache; got != NoCache {
		t.Errorf("new triangle cache = %v, want %v", got, NoCache)
	}
}

func contactGrid() *MeshShape {
	const width = 64
	vertices := make([]V3, 0, (width+1)*(width+1))
	for z := 0; z <= width; z++ {
		for x := 0; x <= width; x++ {
			vertices = append(vertices, V3{float32(x), float32((x*13+z*7)%7) * .17, float32(z)})
		}
	}
	triangles := make([]MeshRecord, 0, 2*width*width)
	for z := 0; z < width; z++ {
		for x := 0; x < width; x++ {
			i := int32(z*(width+1) + x)
			triangles = append(triangles,
				MeshRecord{A: i, B: i + width + 1, C: i + 1, Mask: 1},
				MeshRecord{A: i + 1, B: i + width + 1, C: i + width + 2, Mask: 1},
			)
		}
	}
	return NewMeshShape(vertices, triangles, 1, nil, V3{1, 1, 1})
}

func BenchmarkMeshContactRegather(b *testing.B) {
	mesh := contactGrid()
	c := NewMeshContact(NewStaticShape(mesh, nil, 0), 1)
	low := [2]V3{{29.05, -.31, 31.123}, {30.1, -.31, 31.123}}
	high := [2]V3{{31.95, 1.22, 33.447}, {33.05, 1.22, 33.447}}
	for i := range low {
		c.gather(low[i], high[i])
		if len(c.candidates) < 10 {
			b.Fatal("box found too few triangles")
		}
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		at := i % len(low)
		c.gather(low[at], high[at])
	}
}
