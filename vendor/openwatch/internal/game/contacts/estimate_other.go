// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !amd64

package contacts

import "math"

// hwRsqrt stands for
// in the last bits).
func hwRsqrt(x float32) float32 {
	if x == 0 {
		return float32(math.Copysign(math.Inf(1), float64(x)))
	}
	if x < 0 {
		return float32(math.NaN())
	}
	return float32(1.0 / math.Sqrt(float64(x)))
}

// hwRecip stands for rcpss where the CPU has none: the exact value.
func hwRecip(x float32) float32 {
	if x == 0 {
		return float32(math.Copysign(math.Inf(1), float64(x)))
	}
	return float32(1.0 / float64(x))
}
