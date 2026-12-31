// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"math"
	"testing"
)

// slabY is a horizontal square at height y; up winds it to face down (a ceiling), else up (a floor).
func slabY(y float32, up bool) *MeshShape {
	v := []V3{{-10, y, -10}, {10, y, -10}, {10, y, 10}, {-10, y, 10}}
	recs := []MeshRecord{{0, 2, 1, 3, -1, -1, 1, 0, 0}, {0, 3, 2, -1, -1, 1, 1, 0, 1}}
	if up {
		recs = []MeshRecord{{0, 1, 2, 3, -1, -1, 1, 0, 0}, {0, 2, 3, -1, -1, 1, 1, 0, 1}}
	}
	return NewMeshShape(v, recs, 0xFFFF, nil, V3{1, 1, 1})
}

// Catches: a round budget that is not halved down to 1 by moves whose passes go over
// the limit, or not doubled back up to 20 by the moves that converge again; and an adaptive move that does not report its
// step (MoveResult.Adapted / Over), which mover.move repeats for the run the client makes again in its reconcile. King's
// Row cart top, run 20261112-211458: the client went 20 -> 5 -> 1 into the squeeze under the arch and 2 -> 8 -> 20 out of
// it, two steps a frame; a squeezed body left at more rounds slid further a tick than the client's at 1.
func TestRoundBudgetHalvesAndDoublesBack(t *testing.T) {
	w := NewStaticWorld([]*StaticShape{NewStaticShape(slabY(0, false), nil, 0)})
	b := NewCharacterBody(.5, 1.5, w, 1)
	if b.Budget != roundsMax {
		t.Fatalf("a new body's budget = %d, want %d (initial budget 20)", b.Budget, roundsMax)
	}
	var down []int
	for i := 0; i < 6; i++ {
		b.Adapt(true)
		down = append(down, b.Budget)
	}
	if want := []int{10, 5, 2, 1, 1, 1}; !equalInts(down, want) {
		t.Fatalf("halved budgets = %v, want %v", down, want)
	}
	var up []int
	for i := 0; i < 6; i++ {
		b.Adapt(false)
		up = append(up, b.Budget)
	}
	if want := []int{2, 4, 8, 16, 20, 20}; !equalInts(up, want) {
		t.Fatalf("doubled budgets = %v, want %v", up, want)
	}
	b.Teleport(V3{0, .01, 0})
	r := b.Move(V3{0, 0, .01}, 1.0/60, 20, true)
	if !r.Adapted || r.Over {
		t.Fatalf("a free adaptive move reports Adapted=%v Over=%v, want true false", r.Adapted, r.Over)
	}
	if r = b.Move(V3{0, 0, .01}, 1.0/60, 20, false); r.Adapted {
		t.Fatalf("a move that is not adaptive reports Adapted")
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Catches: a push-out answered from a kept answer that is not the solve's own (PushOut keeps the last answers of a world), or
// one kept under inputs that are not bit for bit the asked ones (-0 and +0 are two keys).
func TestAPushOutIsAnsweredAgainAsItWasSolved(t *testing.T) {
	w := NewStaticWorld([]*StaticShape{NewStaticShape(slabY(0, false), nil, 0)})
	at, a, b := V3{0, -0.2, 0}, V3{0, 0.3, 0}, V3{0, 1.2, 0}
	solved, solvedOK := pushOut(w, at, a, b, 0.3, 1)
	first, firstOK := PushOut(w, at, a, b, 0.3, 1)
	again, againOK := PushOut(w, at, a, b, 0.3, 1)
	if first != solved || firstOK != solvedOK || again != solved || againOK != solvedOK {
		t.Fatalf("push-outs %v %v, %v %v; the solve's %v %v", first, firstOK, again, againOK, solved, solvedOK)
	}
	if solved == at {
		t.Fatalf("the sunk capsule was not pushed out: %v", solved)
	}
	negZero := float32(math.Copysign(0, -1))
	PushOut(w, V3{negZero, -0.2, 0}, a, b, 0.3, 1)
	if w.pushSet != 2 {
		t.Fatalf("answers made %d, want 2: the second ask is kept, -0 is a key of its own", w.pushSet)
	}
}
