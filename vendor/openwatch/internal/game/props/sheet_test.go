// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import "testing"

// Catches: a delta clip's rotation composed on the wrong side. MEASURED on the client's own hit shapes of a standing Roadhog: base
// times delta leaves 4 to 9 mm, delta times base 2 to 4 cm.
func TestAddComposesTheDeltaAfterTheBase(t *testing.T) {
	t.Parallel()
	const half = 0.70710678
	base := BonePose{HasRotation: true, Rotation: Quat{half, 0, 0, half}} // a quarter turn about x
	add := BonePose{HasRotation: true, Rotation: Quat{0, half, 0, half}}  // a quarter turn about y
	got := Add(base, add).Rotation
	want := Quat{0.5, 0.5, 0.5, 0.5}
	for i := range want {
		if d := got[i] - want[i]; d > 1e-5 || d < -1e-5 {
			t.Fatalf("base x add = %v, want %v", got, want)
		}
	}
}
