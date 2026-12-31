// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import "testing"

// STUConfigVarGetEntityVisualYawInDegrees of another entity is its transform's yaw in degrees in (-180, 180], as atan2f gives it.
func TestAnotherEntitysTransformYawIsInDegreesWithinAHalfTurn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ yaw, want float64 }{{s16Turn / 4, 90}, {s16Turn * 3 / 4, -90}, {s16Turn / 2, 180}, {-s16Turn / 8, -45}} {
		got, ok := answer(turnClass, Facts{Yaw: c.yaw}).(float64)
		if !ok || got < c.want-1e-3 || got > c.want+1e-3 {
			t.Errorf("yaw %v: %v, want %v", c.yaw, got, c.want)
		}
	}
}
