// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"math"
	"testing"
)

// Catches (s171): the placement aim's floor test without the faces at its point. A ledge (a top at y 4 for x >= 0, its wall
// down at x = 0): at the ledge's edge both faces are within 0.05 m, the top's normal up and the wall's level; 0.1 m in from
// the edge only the top; a point 0.1 m out in the air none.
func TestFacesNearAreTheTrianglesWithinTheRadiusOfThePoint(t *testing.T) {
	t.Parallel()
	triangles := []Triangle9{
		{0, 4, -5, 0, 4, 5, 5, 4, -5}, // the top, wound so its normal is up
		{0, 4, -5, 0, 0, -5, 0, 4, 5}, // the wall
		{0, 0, 9, 1, 0, 9, 0, 1, 9},   // far away
	}
	masks := []uint16{uint16(Kept), uint16(Kept), uint16(Kept)}
	w := NewWorld(triangles, masks, make([]uint16, 3), "ledge", nil)
	ys := func(at [3]float64) []float64 {
		var out []float64
		for _, f := range w.FacesNear(at, 0.05, Kept) {
			out = append(out, math.Round(f.Normal[1]*1000)/1000)
		}
		return out
	}
	if got := ys([3]float64{0, 4, 0}); len(got) != 2 {
		t.Errorf("at the edge: faces %v, want the top and the wall", got)
	}
	if got := ys([3]float64{0.1, 4, 0}); len(got) != 1 || math.Abs(got[0]) != 1 {
		t.Errorf("0.1 m in: faces %v, want the top alone", got)
	}
	if got := ys([3]float64{-0.1, 4.2, 0}); len(got) != 0 {
		t.Errorf("in the air: faces %v, want none", got)
	}
}
