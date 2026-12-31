// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// countingRand counts its draws.
type countingRand struct {
	expr.Rand
	draws *int
}

func (r countingRand) IntRange(lo, hi int) int {
	*r.draws++
	return r.Rand.IntRange(lo, hi)
}

func (r countingRand) FloatRange(a, b float64) float64 {
	*r.draws++
	return r.Rand.FloatRange(a, b)
}

// A random int or float with equal bounds still draws: the client's IntRandom adds a draw modulo the span plus one
// to the lower bound and its FloatRandom scales a draw by the span, with no test of equal
// bounds, so the script stream moves on as it does for any other bounds.
func TestARandomWithEqualBoundsStillDraws(t *testing.T) {
	draws := 0
	c := newVars(nil)
	c.R = countingRand{c.R, &draws}
	if got := expr.Evaluate(expr.Config{"$": "STUConfigVarIntRandom", "m_min": 4, "m_max": 4}, c); got != expr.I32(4) || draws != 1 {
		t.Fatalf("int random of 4..4 = %#v after %d draws, want 4 after 1", got, draws)
	}
	if got := expr.Evaluate(expr.Config{"$": "STUConfigVarFloatRandom", "m_min": 0.5, "m_max": 0.5}, c); got != expr.F32(0.5) || draws != 2 {
		t.Fatalf("float random of 0.5..0.5 = %#v after %d draws in all, want 0.5 after 2", got, draws)
	}
}
