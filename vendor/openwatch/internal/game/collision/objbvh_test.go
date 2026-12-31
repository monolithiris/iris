// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"math"
	"math/rand/v2"
	"testing"

	"openwatch/internal/game/props"
)

// The tree's ray gives the plain loop's hit (s51): the same distance and triangle, on a random mesh, for random rays, the
// vertical ground probes among them.
func TestObjectBodyMeshTreeGivesTheLoopsHit(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	s := props.Shape{Kind: props.Mesh, Mask: 1}
	for i := 0; i < 600; i++ {
		c := props.Vec{float32(rng.Float64()*20 - 10), float32(rng.Float64() * 6), float32(rng.Float64()*20 - 10)}
		for k := 0; k < 3; k++ {
			s.Vertices = append(s.Vertices, props.Vec{c[0] + float32(rng.Float64()*2-1), c[1] + float32(rng.Float64()*2-1),
				c[2] + float32(rng.Float64()*2-1)})
		}
		mask := uint16(1)
		if i%7 == 0 {
			mask = 2
		}
		s.Records = append(s.Records, props.Record{A: int32(3 * i), B: int32(3*i + 1), C: int32(3*i + 2), Mask: mask})
	}
	tree := treeOf(&s)
	if tree == nil {
		t.Fatal("no tree for a mesh of 600 triangles")
	}
	hits := 0
	for j := 0; j < 4000; j++ {
		o := [3]float64{rng.Float64()*24 - 12, rng.Float64()*10 - 2, rng.Float64()*24 - 12}
		aim := s.Vertices[3*rng.IntN(len(s.Records))] // toward a triangle's corner, so most rays meet the mesh
		d := [3]float64{float64(aim[0]) - o[0] + rng.NormFloat64()*0.3, float64(aim[1]) - o[1], float64(aim[2]) - o[2] + rng.NormFloat64()*0.3}
		if j%2 == 0 {
			d = [3]float64{0, -1, 0}
		}
		l := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
		d = [3]float64{d[0] / l, d[1] / l, d[2] / l}
		length := 3 + rng.Float64()*30
		category := 1 + j%3
		want, wantN := math.Inf(1), -1
		for n, r := range s.Records {
			if int(r.Mask)&category == 0 {
				continue
			}
			if v, ok := rayTriangleBoth(o, d, s.Vertices[r.A], s.Vertices[r.B], s.Vertices[r.C]); ok && v >= 0 && v <= length && v < want {
				want, wantN = v, n
			}
		}
		got, gotN := tree.ray(&s, o, d, length, category)
		if gotN != wantN || (wantN >= 0 && got != want) {
			t.Fatalf("ray %d: tree %d at %v, loop %d at %v", j, gotN, got, wantN, want)
		}
		if wantN >= 0 {
			hits++
		}
	}
	if hits < 800 {
		t.Fatalf("only %d of 4000 rays hit: the check proves little", hits)
	}
}
