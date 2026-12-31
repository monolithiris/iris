// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"math"
	"math/rand"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// A sweep walks a mesh's BVH front to back: at a node split along an axis the left child first only when the
// move goes up that axis. The tree here: the root splits x into a leaf of triangles 0, 1 and a node split along y
// into leaves 2 and 3. A mesh keeps triangle 1 alone of the data's first two, so its records are numbered 1, 2, 3.
// A tree that misses a triangle leaves the order as it was (glorp-doom's).
func TestASweepWalksTheBVHFrontToBack(t *testing.T) {
	v := []V3{{0, 0, 0}, {1, 0, 0}, {0, 0, 1}}
	m := NewMeshShape(v, []MeshRecord{{A: 0, B: 1, C: 2, Number: 1}, {A: 0, B: 1, C: 2, Number: 2}, {A: 0, B: 1, C: 2, Number: 3}},
		0xFFFF, nil, V3{1, 1, 1})
	m.Walk = []MeshNode{{Next: 2, Axis: 0}, {Next: 0, Count: 2}, {Next: 2, Axis: 1}, {Next: 2, Count: 1}, {Next: 3, Count: 1}}
	for _, c := range []struct {
		delta V3
		want  []int
	}{
		{V3{1, 1, 0}, []int{0, 1, 2}},  // up x and y: number order
		{V3{0, -1, 0}, []int{2, 1, 0}}, // straight down: every right child first
		{V3{1, -1, 0}, []int{0, 2, 1}},
		{V3{-1, 1, 0}, []int{1, 2, 0}},
	} {
		if got := m.walkOrder([]int{0, 1, 2}, c.delta); !slices.Equal(got, c.want) {
			t.Errorf("delta %v: walk %v, want %v", c.delta, got, c.want)
		}
	}
	m.Walk, m.ranks = m.Walk[:4], [8][]int32{} // the leaf of triangle 3 is gone
	if got := m.walkOrder([]int{0, 1, 2}, V3{0, -1, 0}); !slices.Equal(got, []int{0, 1, 2}) {
		t.Errorf("a broken tree: walk %v, want number order", got)
	}
}

// A placed body keeps its turn normalised by the refined rsqrtps estimate. MEASURED in a memory dump of the
// client on the Practice Range (2026-10-31 21:46, glorp-doom's): a railing placed with (0, 0x3F73EB78, 0, 0x3E9B6C7E) is
// kept as (0, 0x3F73EB77, 0, 0x3E9B6C7D). CPU.
func TestAPlacedBodyKeepsItsTurnNormalised(t *testing.T) {
	f := math.Float32frombits
	// 1/(1<<22) = 2^-22 = 2 float32 ULPs at |x|~1 (mantissa 23 bits); cross-CPU.
	approx := cmpopts.EquateApprox(1.0/(1<<22), 0)
	want := Quat{0, f(0x3F73EB77), 0, f(0x3E9B6C7D)}
	if got := BodyTurn(Quat{0, f(0x3F73EB78), 0, f(0x3E9B6C7E)}); !cmp.Equal(got, want, approx) {
		t.Errorf("the railing's turn %v, want near %v", got, want)
	}
	if got := BodyTurn(Identity); !cmp.Equal(got, Identity, approx) {
		t.Errorf("the identity turned %v", got)
	}
}

// A body's sweeps from what is kept round it (Around) meet what sweeps of the whole map do, step by step along walks that leave the
// kept box and come back, over a mesh, a turned mesh and a hull, for two maps and two categories.
func TestSweepsAroundABodyMeetWhatSweepsOfTheMapDo(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	world := func() *StaticWorld {
		var v []V3
		var tris []MeshRecord
		for i := range int32(300) {
			at := V3{rng.Float32() * 20, rng.Float32() * 6, rng.Float32() * 20}
			for range 3 {
				v = append(v, V3{at[0] + rng.Float32()*3, at[1] + rng.Float32(), at[2] + rng.Float32()*3})
			}
			tris = append(tris, MeshRecord{A: 3 * i, B: 3*i + 1, C: 3*i + 2, W0: -1, W1: -1, W2: -1, Mask: uint16(1 + i%2), Number: i})
		}
		turned := &Body{T: V3{3, 0, 25}, Q: Quat{0, 0.6, 0, 0.8}}
		return NewStaticWorld([]*StaticShape{
			NewStaticShape(NewMeshShape(v, tris, 3, nil, V3{1, 1, 1}), nil, 0),
			NewStaticShape(NewMeshShape(v, tris, 3, nil, V3{1, 1, 1}), turned, 1),
			NewStaticShape(boxHull(V3{10, 3, 10}, V3{2, 1, 2}), nil, 2),
		})
	}
	worlds := [2]*StaticWorld{world(), world()}
	disc := []V3{{0.3, 0, 0}, {-0.3, 0, 0}, {0, 0, 0.3}, {0, 0, -0.3}, {}}
	around := new(Around)
	hits, misses, kept := 0, 0, 0
	for walk := range 200 {
		at := V3{rng.Float32() * 20, rng.Float32() * 7, rng.Float32() * 20}
		way := V3{rng.Float32() - 0.5, rng.Float32() - 0.5, rng.Float32() - 0.5}
		for step := range 12 {
			w, category := worlds[step/3%2], 1+step/2%2
			at = add(at, way)
			end := add(at, V3{0, -0.5, 0})
			box := around.low
			got, ok := SceneSweepAround(w, around, nil, at, end, disc, 0.015, category)
			if want, wantOK := SceneSweepOver(w, nil, at, end, disc, 0.015, category); got != want || ok != wantOK {
				t.Fatalf("walk %d at %v: %+v %v, the map's %+v %v", walk, at, got, ok, want, wantOK)
			}
			if box == around.low {
				kept++
			}
			if ok {
				hits++
			} else {
				misses++
			}
		}
	}
	if hits == 0 || misses == 0 || kept == 0 {
		t.Fatalf("a case was never met: %d hits, %d misses, %d sweeps from the kept box", hits, misses, kept)
	}
}
