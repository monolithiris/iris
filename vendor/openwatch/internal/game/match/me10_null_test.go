// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"testing"

	"openwatch/internal/game/stu/stuname"
)

// TestMadeEntitiesReadTheVelocityAndTheLocalPlayerFlag: made entities read STUConfigVarGetEntityVelocityVector (an entity's velocity;
// always writes, (0,0,0) for an entity without a mover) and STUConfigVarShouldApplyConsoleBalanceAdjustments (the local player flag, false
// for the client's local player) as values, never null. Before me10 Ashe's B.O.B. 25C3, the RIP-Tire 039C and Sigma's 18B7
// read the velocity null, and 25C3, the Symmetra turret 2658 and the Torbjorn turret 28B7 the flag.
func TestMadeEntitiesReadTheVelocityAndTheLocalPlayerFlag(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for _, c := range []struct {
		hero    string
		buttons int
		ult     bool
	}{{"Ashe", btnUltimate, true}, {"Torbjörn", btnShift, false}, {"Symmetra", btnShift, false},
		{"Junkrat", btnUltimate, true}, {"Sigma", zBtnE, false}} {
		t.Run(c.hero, func(t *testing.T) {
			t.Parallel()
			var guid uint64
			for _, h := range deps.Heroes.All() {
				if h.Name == c.hero {
					guid = h.GUID
				}
			}
			if guid == 0 {
				t.Fatalf("no hero %s", c.hero)
			}
			rows := me5Run(t, guid, c.buttons, c.ult)
			if len(rows) == 0 {
				t.Fatalf("%s: nothing made", c.hero)
			}
			for _, r := range rows {
				for _, class := range []string{stuname.STUConfigVarGetEntityVelocityVector, stuname.STUConfigVarShouldApplyConsoleBalanceAdjustments} {
					if strings.Contains(r, class) {
						t.Errorf("%s: made entity reads %s as null: %s", c.hero, class, r)
					}
				}
			}
		})
	}
}
