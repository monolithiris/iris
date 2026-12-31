// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
)

// A NaN is never the same value as another NaN: the client's value compare compares floats with `==` (case 3), which
// is false for NaN, so a NaN written over a NaN is a change.
func TestANaNIsNeverTheSameAsANaN(t *testing.T) {
	if expr.Same(math.NaN(), math.NaN()) {
		t.Errorf("NaN is the same as NaN")
	}
	if expr.Same(expr.Array{math.NaN()}, expr.Array{math.NaN()}) {
		t.Errorf("[NaN] is the same as [NaN]")
	}
	if !expr.Same(0.5, 0.5) {
		t.Errorf("0.5 is not the same as 0.5")
	}
}

// Catches: a Workshop text that each client formats (a parameter copy over 0x4933) counted as changed at every tick, so the
// frames' diff (diffVars) resent it to every viewer each tick. The same pointer, or the same text and value map, is the same.
func TestAClientTextIsTheSameAsItself(t *testing.T) {
	m := expr.Map{Items: []expr.MapItem{{Key: 1, Value: "x"}}}
	a := &expr.ClientText{Text: "Ana", Value: m}
	if !expr.Same(a, a) {
		t.Error("a client text is not the same as itself")
	}
	if !expr.Same(a, &expr.ClientText{Text: "Ana", Value: expr.Map{Items: []expr.MapItem{{Key: 1, Value: "x"}}}}) {
		t.Error("two client texts with the same text and map are not the same")
	}
	if expr.Same(a, &expr.ClientText{Text: "Mercy", Value: m}) || expr.Same(a, "Ana") {
		t.Error("a client text is the same as another text or a string")
	}
}
