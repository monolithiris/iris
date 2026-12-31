// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

// Tiny is the engine's "not zero" for squared lengths (xmmword_7FF78B585E10).
const Tiny = tiny

// Sub is a - b in float32.
func Sub(a, b V3) V3 { return sub(a, b) }

// Add is a + b in float32.
func Add(a, b V3) V3 { return add(a, b) }

// Dot is the engine's dot product.
func Dot(a, b V3) float32 { return dot(a, b) }

// Cross is the engine's cross product.
func Cross(a, b V3) V3 { return cross(a, b) }

// Scale is a * s in float32.
func Scale(a V3, s float32) V3 { return scale(a, s) }

// Neg is -a.
func Neg(a V3) V3 { return neg(a) }

// Rsqrt is the engine's normalising reciprocal square root.
func Rsqrt(x float32) float32 { return rsqrt(x) }

// RsqrtEstimate stands for rsqrtps.
func RsqrtEstimate(x float32) float32 { return rsqrtEstimate(x) }

// RecipEstimate stands for rcpps.
func RecipEstimate(x float32) float32 { return recipEstimate(x) }

// Sphere shapes' and others' kinds are Kind* constants; MaxF32 is the largest float32.
const MaxF32 = fltMax
