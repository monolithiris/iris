// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/combat"
)

// Catches: Repair Pack's ranking (STUStatescriptTrackTargetsSortRuleByHealthMissingRestorableHealth) reading the whole pools (s157b summed combat.PoolsOf) where the client reads
// the health component's slots +0x48 and +0x58, which the fills with and
// : the flagged sums, which leave a temporary part (an ability's pool that holds what it was given) out of both the
// now and the most. A body at 200 of 250 health given a temporary 50 shield reads 200 of 250, not 250 of 300; a lasting part
// counts. (The difference most - now is the same either way for a body's temporary part, whose most falls with what it holds.)
func TestS174RankingHealthLeavesTheTemporaryPartsOut(t *testing.T) {
	t.Parallel()
	v := combat.NewVitals(0xA0001234, 250, 0, 0)
	v.SetMost([3]float64{250, 0, 0}, [3]float64{})
	v.Now[0] = 200
	if !v.AddPart("shield", 2, 7, 50, true) {
		t.Fatal("no part added")
	}
	if now, most := restorable(v.Pools()); now != 200 || most != 250 {
		t.Errorf("restorable = %v of %v, want 200 of 250: the temporary 50 left out (whole pools %v of %v)", now, most, v.Total(), v.MostTotal())
	}
	if !v.AddPart("armour", 1, 8, 25, false) {
		t.Fatal("no lasting part added")
	}
	if now, most := restorable(v.Pools()); now != 225 || most != 275 {
		t.Errorf("restorable = %v of %v, want 225 of 275: a lasting part counts", now, most)
	}
}
