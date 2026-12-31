// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import "testing"

// Catches: a step costed otherwise than the client's relaxation: the candidate's 4 * (1 - v), the Distance
// Constraint's d, a data constraint's d times its extra, 2 and the random term for a transition of type 2 or 3, d + 16 from a node
// inside a volume, f = g + 1.1 * h at the middle.
func TestAStepCostsAsTheClientsRelaxation(t *testing.T) {
	e, p, c := [3]float32{-0.5, 0, 0}, [3]float32{0, 0, 0}, [3]float32{1, 0, 0}
	// m = (0.5, 0, 0), d = |e - p| + |m - p| = 1
	none := Rules{}
	r := pathRandom(1)
	cases := []struct {
		name string
		step relaxation
		want float32
	}{
		{"a walk in the open", relaxation{e: e, p: p, c: c, rules: &none}, 1},
		{"a walk by the edge", relaxation{e: e, p: p, c: c, edge: true, rules: &none}, 4 + 1},
		{"a walk out of a volume", relaxation{e: e, p: p, c: c, rules: &none, inside: true}, 1 + (1 + 16)},
	}
	for _, k := range cases {
		got, m := k.step.cost(&r)
		if got != k.want || m != [3]float32{0.5, 0, 0} {
			t.Errorf("%s: cost %v at %v, want %v at (0.5, 0, 0)", k.name, got, m, k.want)
		}
	}
	// a data constraint with extra cost 3 over the whole cylinder: d + d * 3
	at := Voxel{}
	ruled := Rules{Constraints: []Constraint{{Center: at.Point(), Radius: 10, Height: 10, MinExtra: 3, MaxExtra: 3}}}
	if got, _ := (relaxation{e: e, p: p, c: c, at: at, rules: &ruled}).cost(&r); got != 4 {
		t.Errorf("a walk under a constraint: cost %v, want 4", got)
	}
	// a jump draws one number: 1 + (2 * (n * 2^-32) + 2)
	draw := pathRandom(7)
	n := draw
	want := float32(1) + (float32(n.next())*randomUnit*2 + 2)
	if got, _ := (relaxation{e: e, p: p, c: c, rules: &none, kind: stepJump}).cost(&draw); got != want {
		t.Errorf("a jump: cost %v, want %v", got, want)
	}
	if got := weighed(2, 10); got != 10*float32(1.1)+2 {
		t.Errorf("f = %v, want 13", got)
	}
}
