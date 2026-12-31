// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches (item 1): no star lighting (round 27: the server answered the thresholds STUConfigVarGetCurrentGameModeScoreArray null): 0x1462 n53 gives the
// mode entity's synced #8650e the retail thresholds, which the client's n45 lights the stars by.
func TestARetributionStarThresholdsReachTheScoreGraph(t *testing.T) {
	a, _ := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	a.run(1)
	got, ok := a.m.modeVar(8650).(expr.Array)
	if !ok || len(got) != 5 || expr.Float(got[0]) != 2500 || expr.Float(got[2]) != 10000 {
		t.Fatalf("#8650e = %v, want the five thresholds from 2500", a.m.modeVar(8650))
	}
}
