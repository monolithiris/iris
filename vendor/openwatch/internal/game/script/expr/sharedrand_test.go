// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import "testing"

// The shared stream is one sequence for every caller: two scripts drawing in turn get the stream's consecutive values,
// where two streams seeded alike (NewRand(1) per component) give both scripts the same values.
func TestTwoScriptsOnTheSharedStreamDrawInTurn(t *testing.T) {
	t.Parallel()
	shared := NewSharedRand(7)
	same := 0
	for i := 0; i < 32; i++ {
		first := shared.IntRange(0, 1<<20)
		second := shared.IntRange(0, 1<<20)
		if first == second {
			same++
		}
	}
	if same > 1 {
		t.Fatalf("%d of 32 turn pairs drew the same value from one stream", same)
	}
	a, b := NewSharedRand(7), NewSharedRand(7)
	for i := 0; i < 8; i++ {
		if a.IntRange(0, 1000) != b.IntRange(0, 1000) {
			t.Fatal("one seed gave two sequences")
		}
	}
}

// The stock mapping of a 32-bit draw: an int is lo + draw % (span+1), in [lo, hi]; a float is
// lo + (hi-lo)*draw*2^-32 in single precision, in [lo, hi); equal bounds give the bound.
func TestTheSharedStreamMapsADrawAsTheClient(t *testing.T) {
	t.Parallel()
	r := NewSharedRand(3)
	for i := 0; i < 2000; i++ {
		if v := r.IntRange(-2, 3); v < -2 || v > 3 {
			t.Fatalf("int %d outside [-2, 3]", v)
		}
		if f := r.FloatRange(1.75, 2.5); f < 1.75 || f > 2.5 {
			t.Fatalf("float %v outside [1.75, 2.5]", f)
		}
	}
	if v := r.IntRange(5, 5); v != 5 {
		t.Fatalf("equal int bounds gave %d", v)
	}
	if f := r.FloatRange(2, 2); f != 2 {
		t.Fatalf("equal float bounds gave %v", f)
	}
}
