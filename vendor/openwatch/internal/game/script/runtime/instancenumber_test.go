// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import "testing"

// Catches: an instance context whose number is not the instance's id, the number its state handles carry
// (expr.InstanceNumberClass, STUConfigVarGetStatescriptInstanceID).
func TestAnInstanceContextNumbersItsInstance(t *testing.T) {
	t.Parallel()
	inst := &Instance{ID: 12}
	if n, ok := inst.Context(nil).InstanceNumber(); !ok || n != 12 {
		t.Fatalf("InstanceNumber = %d %v, want 12 true", n, ok)
	}
}
