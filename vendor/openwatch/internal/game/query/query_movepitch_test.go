// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// STUConfigVarGetEntityVisualPitchInDegrees is the pitch of any entity's movement state in degrees, down positive: the int16 at state +0x42
// x 2 pi / 65536 x 57.29578. Reinhardt's Earthshatter foe read it as null (fx13/fx14). The null id answers 0.0.
func TestMovementPitchOfAnyEntityIsItsPitchInDegrees(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ units, want float64 }{{0, 0}, {16384, 90}, {-8192, -45}} {
		got, ok := answer(movePitchClass, Facts{Pitch: c.units}).(float64)
		if !ok || got != c.want {
			t.Fatalf("pitch %v units: %v, want %v", c.units, got, c.want)
		}
	}
	if v, ok := expr.NoEntityAnswer(movePitchClass); !ok || v != 0.0 {
		t.Fatalf("null id: %v %v, want 0.0", v, ok)
	}
}
