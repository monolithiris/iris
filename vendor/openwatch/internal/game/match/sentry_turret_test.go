// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"testing"
)

// Catches: Symmetra's Sentry Turret never standing. Her shift graph 0x157E fires volley n30 (sync 0, no damage, no landing
// spec) whose projectile entity 0x2658 is the turret itself; the owner's client makes nothing for a sync-0 volley, and the
// server flew only damaging, predicted or landing volleys, so 0x2658 (graphs 0x157F/0x1590) and its AI controller 0x0256
// (graph 0x0191) were never made. Fails without combat's ownGraphs clause in launch.
func TestSymmetrasSentryTurretIsMadeAndRunsItsGraphs(t *testing.T) {
	t.Parallel()
	made := deployProbe(t, "Symmetra", btnShift, false, false, 1)
	var turret, controller bool
	for _, m := range made {
		turret = turret || (strings.HasPrefix(m, "2658[") && strings.Contains(m, "157F:"))
		controller = controller || (strings.HasPrefix(m, "0256[") && strings.Contains(m, "191:"))
	}
	if !turret || !controller {
		t.Fatalf("1 s after Symmetra's shift the made entities are %v, want 2658[157F:..] and 0256[191:..]", made)
	}
}
