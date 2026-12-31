// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/roles"
)

// Every class of the role table's trusted_native family is answered as the client answers it, so a polled switch that reads
// one is sent: the body's own velocity (STUConfigVarGetEntityVelocityVector, trusted_native.entity_velocity) among them, which the ball form's speed
// bands read.
func TestEveryTrustedNativeOfTheRoleTableIsSent(t *testing.T) {
	t.Parallel()
	members := roles.Default().Members("trusted_native")
	if len(members) == 0 {
		t.Fatal("the role table has no trusted_native family")
	}
	for _, m := range members {
		if !driver.TrustedNative(m.Class) {
			t.Errorf("%s (%s) is in the trusted_native family but TrustedNative refuses it", m.Class, m.Role)
		}
	}
}
