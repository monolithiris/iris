// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
)

// Every unit Storm Rising's spawn service makes is a made body on a made controller with an AI engine (the one maker,
// rostermaker.go), carrying its spawn job.
func TestInstalledStormRisingUsesAuthoredControllers(t *testing.T) {
	a, _ := stormRisingStory(t)
	a.run(1)
	units := a.stormUnits()
	if len(units) == 0 {
		t.Fatal("no garage units to inspect")
	}
	for _, unit := range units {
		if _, _, ok := a.m.made.AIOf(unit.ID); !ok || a.unitControl(unit) == nil || !unit.HasSpawnJob {
			t.Errorf("%s is not a made body on a made controller of a spawn job", unit.Name())
		}
	}
}
