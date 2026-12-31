// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// Catches a map object's hard point (STUConfigVarGetEntityHardPointPosition, 0C2C asks it of the objects it carries; nl6) placed without the object's
// placement rotation or scale: a local +X point of an object turned 90 degrees about +Y and scaled 2 lands at -Z*2.
func TestAMapObjectsHardPointTurnsWithTheObject(t *testing.T) {
	t.Parallel()
	s := math.Sqrt(0.5)
	got := placeLocal([3]float64{10, 0, 0}, [4]float64{0, s, 0, s}, [3]float64{2, 2, 2}, [3]float64{1, 0, 0})
	if math.Abs(got[0]-10) > 1e-9 || math.Abs(got[2]+2) > 1e-9 || math.Abs(got[1]) > 1e-9 {
		t.Errorf("turned point = %v, want (10, 0, -2)", got)
	}
	if got := placeLocal([3]float64{1, 2, 3}, [4]float64{}, [3]float64{}, [3]float64{1, 1, 1}); got != [3]float64{2, 3, 4} {
		t.Errorf("unturned unscaled point = %v, want (2, 3, 4)", got)
	}
}
