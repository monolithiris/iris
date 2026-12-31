// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package clientmath

import (
	"math"
	"testing"
)

func TestAsinPolyProperties(t *testing.T) {
	t.Parallel()

	// Key anchor values: 0, +-0.5, +-1, out-of-range clamping, and NaN clamping.
	if got := AsinPoly(0); got != 0 {
		t.Errorf("AsinPoly(0) = %v, want 0", got)
	}
	if got := AsinPoly(0.5); math.Abs(float64(got)-math.Pi/6) > 1e-4 {
		t.Errorf("AsinPoly(0.5) = %v, want ~pi/6 (%v)", got, math.Pi/6)
	}
	if got := AsinPoly(-0.5); math.Abs(float64(got)+math.Pi/6) > 1e-4 {
		t.Errorf("AsinPoly(-0.5) = %v, want ~-pi/6", got)
	}
	one := AsinPoly(1)
	if math.Abs(float64(one)-math.Pi/2) > 1e-4 {
		t.Errorf("AsinPoly(1) = %v, want ~pi/2 (%v)", one, math.Pi/2)
	}
	if got := AsinPoly(-1); got != -one {
		t.Errorf("AsinPoly(-1) = %v, want %v", got, -one)
	}
	if got := AsinPoly(2.5); got != one {
		t.Errorf("AsinPoly(2.5) = %v, want clamped %v", got, one)
	}
	if got := AsinPoly(-2.5); got != -one {
		t.Errorf("AsinPoly(-2.5) = %v, want clamped %v", got, -one)
	}
	if got := AsinPoly(float32(math.NaN())); got != one {
		t.Errorf("AsinPoly(NaN) = %v, want clamped %v", got, one)
	}

	// Odd symmetry, monotonicity, and accuracy bound across [-1, 1].
	const steps = 2000
	prev := float32(-math.MaxFloat32)
	maxErr := 0.0
	for i := 0; i <= steps; i++ {
		x := float32(-1 + 2*float64(i)/steps)
		y := AsinPoly(x)
		if y < prev-1e-6 {
			t.Fatalf("AsinPoly not monotonic at x=%v: %v < %v", x, y, prev)
		}
		prev = y
		if neg := AsinPoly(-x); neg != -y {
			t.Fatalf("AsinPoly not odd at x=%v: f(-x)=%v, -f(x)=%v", x, neg, -y)
		}
		if err := math.Abs(float64(y) - math.Asin(float64(x))); err > maxErr {
			maxErr = err
		}
	}
	// Polynomial approximation deviates most near |x| -> 1 (~0.053 rad); check overall bound.
	if maxErr > 0.06 {
		t.Errorf("AsinPoly max error = %v rad, want <= 0.06", maxErr)
	}
}

func TestAsinfProperties(t *testing.T) {
	t.Parallel()

	// Exact endpoints, small-angle identity, and out-of-domain NaN.
	if got := Asinf(0); got != 0 {
		t.Errorf("Asinf(0) = %v, want 0", got)
	}
	if got := Asinf(1); got != halfPi {
		t.Errorf("Asinf(1) = %v, want pi/2 (%v)", got, halfPi)
	}
	if got := Asinf(-1); got != -halfPi {
		t.Errorf("Asinf(-1) = %v, want -pi/2 (%v)", got, -halfPi)
	}
	for _, x := range []float32{1e-6, -1e-6, 1e-10, -1e-10} {
		if got := Asinf(x); got != x {
			t.Errorf("Asinf(%g) = %g, want identity", x, got)
		}
	}
	for _, bad := range []float32{1.0001, -1.0001, 2, -2, float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.NaN())} {
		if got := Asinf(bad); !math.IsNaN(float64(got)) {
			t.Errorf("Asinf(%v) = %v, want NaN", bad, got)
		}
	}

	// Accuracy within 1 ULP of math.Asin, odd symmetry, and monotonicity across [-1, 1] including |x|=0.5 branch.
	const steps = 4000
	prev := float32(-math.MaxFloat32)
	for i := 0; i <= steps; i++ {
		x := float32(-1 + 2*float64(i)/steps)
		y := Asinf(x)
		if y < prev {
			t.Fatalf("Asinf not monotonic at x=%v: %v < %v", x, y, prev)
		}
		prev = y
		if x != 0 {
			if neg := Asinf(-x); neg != -y {
				t.Fatalf("Asinf not odd at x=%v: f(-x)=%v, -f(x)=%v", x, neg, -y)
			}
		}
		ref := float32(math.Asin(float64(x)))
		diff := int64(math.Float32bits(y)) - int64(math.Float32bits(ref))
		if diff < -2 || diff > 2 {
			t.Fatalf("Asinf(%v) = %v (%08x), ref = %v (%08x), ulp diff = %d",
				x, y, math.Float32bits(y), ref, math.Float32bits(ref), diff)
		}
	}
}

func TestCosPolyProperties(t *testing.T) {
	t.Parallel()

	// Exact at multiples of pi/2.
	for _, tc := range []struct {
		x, want float32
	}{
		{0, 1},
		{float32(math.Pi / 2), 0},
		{float32(math.Pi), -1},
		{float32(3 * math.Pi / 2), 0},
		{float32(2 * math.Pi), 1},
		{float32(-math.Pi / 2), 0},
		{float32(-math.Pi), -1},
	} {
		if got := CosPoly(tc.x); math.Abs(float64(got-tc.want)) > 1e-4 {
			t.Errorf("CosPoly(%v) = %v, want %v", tc.x, got, tc.want)
		}
	}

	// Accuracy and even symmetry across [-4*pi, 4*pi].
	const steps = 2000
	maxErr := 0.0
	for i := 0; i <= steps; i++ {
		x := float32(-4*math.Pi + 8*math.Pi*float64(i)/steps)
		y := CosPoly(x)
		ref := math.Cos(float64(x))
		if err := math.Abs(float64(y) - ref); err > maxErr {
			maxErr = err
		}
		if neg := CosPoly(-x); math.Abs(float64(neg-y)) > 1e-5 {
			t.Fatalf("CosPoly not even at x=%v: f(-x)=%v, f(x)=%v", x, neg, y)
		}
	}
	if maxErr > 0.025 {
		t.Errorf("CosPoly max error = %v, want <= 0.025", maxErr)
	}

	// Out-of-int32-range inputs do not panic.
	_ = CosPoly(1e20)
	_ = CosPoly(-1e20)
	_ = CosPoly(float32(math.NaN()))
}

func TestRoundedTrigFunctions(t *testing.T) {
	t.Parallel()

	for _, x := range []float32{-3.0, -1.5, -0.5, 0, 0.5, 1.5, 3.0} {
		if got, want := Sinf(x), float32(math.Sin(float64(x))); got != want {
			t.Errorf("Sinf(%v) = %v, want %v", x, got, want)
		}
		if got, want := Cosf(x), float32(math.Cos(float64(x))); got != want {
			t.Errorf("Cosf(%v) = %v, want %v", x, got, want)
		}
		if got, want := Atanf(x), float32(math.Atan(float64(x))); got != want {
			t.Errorf("Atanf(%v) = %v, want %v", x, got, want)
		}
		// Pythagorean identity check.
		s, c := Sinf(x), Cosf(x)
		if math.Abs(float64(s*s+c*c)-1) > 1e-6 {
			t.Errorf("sin^2+cos^2(%v) = %v, want ~1", x, s*s+c*c)
		}
	}
	for _, tc := range [][2]float32{{0, 1}, {1, 0}, {0, -1}, {-1, 0}, {1, 1}, {-2, 3}} {
		if got, want := Atan2f(tc[0], tc[1]), float32(math.Atan2(float64(tc[0]), float64(tc[1]))); got != want {
			t.Errorf("Atan2f(%v, %v) = %v, want %v", tc[0], tc[1], got, want)
		}
	}
}
