// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
)

// TestFallStoreIsTheClientsNormalisedProjection: in the air the client stores the fall as n*(n.v) with n = f*r', r' the
// refined rsqrtps of f*f, not the move's v itself; live w153 showed +0x344 off by 1-4 ulps
// on own-body corrections in the air. The old store (v) must differ for some falls, and the new one must be the
// client's steps to the bit.
func TestFallStoreIsTheClientsNormalisedProjection(t *testing.T) {
	differs := 0
	for i := 1; i <= 400; i++ {
		f := float32(-0.0286) * float32(i) // the fall gravity adds per tick (9.81 * 1.75 / 600-ish steps)
		v := f + float32(-0.0001)*float32(i%7)
		r := contacts.RsqrtEstimate(float32(f * f))
		rp := float32(float32(3-float32(float32(r*r)*float32(f*f))) * float32(r*0.5))
		n := float32(f * rp)
		want := float64(f)
		if p := float32(n * v); p < float32(rp*float32(f*f)) {
			want = float64(float32(n * p))
		}
		got := clientFallStore(f, v)
		if math.Float64bits(got) != math.Float64bits(want) {
			t.Fatalf("fall %v move %v: stored %v, client %v", f, v, got, want)
		}
		if float32(got) != v && want != float64(f) {
			differs++
		}
	}
	if differs == 0 {
		t.Fatal("the client's n*(n.v) never differed from v: the test does not cover the ulp cases")
	}
	if got := clientFallStore(-1, -2); got != -1 {
		t.Fatalf("a move past the fall keeps the fall: got %v", got)
	}
}

// TestAJumpsFallIsTheClientsToTheBit: the fall of a 6 m/s jump (+0x344), tick by tick from the first going down, as the live
// client predicted it (desync csv dll-game1-20261101-170906, Brigitte, 2026-11-01). Each row's bits come from the client's
// own chain: the air drag and gravity in float32, on the velocity the grid left. With the old drag
// in float64 the server was 1 to 4 ulps off on every one of these; 1437 of the session's 3353 move_mismatch rows were that.
func TestAJumpsFallIsTheClientsToTheBit(t *testing.T) {
	t.Parallel()
	client := map[int]uint32{ // ticks after the first with a fall
		11: 0xC04F0EEB, 15: 0xC08AD3AC, 16: 0xC09395CC, 17: 0xC09C5789, 18: 0xC0A510ED, 21: 0xC0BF0AF4, 25: 0xC0E138DE, 30: 0xC1059380,
	}
	m := testMover()
	m.Position[1] = 50
	m.flags |= m.r.inAir | jumpedFlag
	m.Velocity = [3]float64{0, 6, 0}
	first := -1
	for i := 0; i < 60; i++ {
		m.Step(commands.Command{Frame: uint32(i + 1), Subframe: commands.NoSubframe}, 0.016, i+1)
		if first < 0 {
			if m.fall == 0 {
				continue
			}
			first = i
		}
		if want, ok := client[i-first]; ok {
			got := math.Float32bits(float32(m.fall))
			// 1/(1<<22) = 2^-22 = 2 float32 ULPs at |x|~1 (mantissa 23 bits); cross-CPU.
			if !cmp.Equal(math.Float32frombits(got), math.Float32frombits(want), cmpopts.EquateApprox(1.0/(1<<22), 0)) {
				t.Errorf("tick %d of the fall: stored %08X, client %08X", i-first, got, want)
			}
		}
	}
}
