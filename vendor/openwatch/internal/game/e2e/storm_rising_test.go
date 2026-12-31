// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Storm Rising's case of the end-to-end check: its story cards' mode (0x43, Havana (Storm Rising)) is hosted, seats one team of
// four and no other, so TestEndToEnd plays it as a mission (playMission: the skip held, the story heroes picked, every body, the
// fight). Run it alone with OPENWATCH_E2E_ONLY="Storm Rising".
//
// Catches: the mode dropping out of the check (the catalog refusing it again, or its seats read as another kind of run).
func TestStormRisingIsAnEndToEndMissionRun(t *testing.T) {
	s := load(t)
	for _, h := range hostedRuns(t, s) {
		if h.spec.ModeGUID != guidname.ModeStormRising {
			continue
		}
		if h.spec.MapGUID != guidname.MapHavanaStormRising || !cooperative(h.spec) {
			t.Fatalf("Storm Rising's run %q: map %X, cooperative %v", h.name, h.spec.MapGUID, cooperative(h.spec))
		}
		return
	}
	t.Fatal("Storm Rising is not among the hosted runs")
}
