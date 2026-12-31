// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"math"
	"runtime"
	"testing"
)

// TestTheEstimatesAreTheCPUsTableNotTheExactValue: the client refines rsqrtps and rcpps, the CPU's 12-bit estimates
// (relative error at most 1.5 * 2^-12), so on amd64 the server's estimates must be those, not 1/sqrt(x) and 1/x.
func TestTheEstimatesAreTheCPUsTableNotTheExactValue(t *testing.T) {
	t.Parallel()
	if runtime.GOARCH != "amd64" {
		t.Skip("the estimates are the CPU's only on amd64")
	}
	const bound = 1.5 / 4096
	inexactR, inexactC := 0, 0
	for i := 1; i < 2000; i++ {
		x := float32(i) * 0.37
		r, exactR := float64(rsqrtEstimate(x)), 1/math.Sqrt(float64(x))
		c, exactC := float64(recipEstimate(x)), 1/float64(x)
		if e := math.Abs(r-exactR) / exactR; e > bound {
			t.Fatalf("rsqrt estimate of %v: %v, relative error %v > %v", x, r, e, bound)
		}
		if e := math.Abs(c-exactC) / exactC; e > bound {
			t.Fatalf("recip estimate of %v: %v, relative error %v > %v", x, c, e, bound)
		}
		if float32(r) != float32(exactR) {
			inexactR++
		}
		if float32(c) != float32(exactC) {
			inexactC++
		}
	}
	if inexactR < 1000 || inexactC < 1000 {
		t.Fatalf("estimates equal the exact float32 too often (rsqrt %d, recip %d of 1999 inexact): not the CPU's table",
			inexactR, inexactC)
	}
	if !math.IsInf(float64(rsqrtEstimate(0)), 1) || !math.IsInf(float64(recipEstimate(0)), 1) {
		t.Fatal("the estimates of 0 must be +Inf")
	}
}
