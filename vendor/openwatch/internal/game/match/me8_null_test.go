// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"testing"

	"openwatch/internal/game/stu/stuname"
)

// TestMadeEntitiesReadTheirTagAndTheNullResource: the target-tag test STUConfigVarDoesEntityHaveTag of a made entity's graph
// (the turret and sentry controllers 0070 n69 / 0191 n53, Orisa's 14A1 graph 0BD8, the RIP-Tire's 01CF) and the null resource
// STUConfigVarGetCurPvPPhase are answered, not null (me8).
func TestMadeEntitiesReadTheTagTestAndTheNullResource(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for _, c := range []struct {
		hero    string
		buttons int
		ult     bool
	}{{"Torbjörn", btnShift, false}, {"Symmetra", btnShift, false}, {"Orisa", zBtnE, false}, {"Junkrat", btnUltimate, true},
		{"D.Va", btnUltimate, true}} {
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
				for _, class := range []string{stuname.STUConfigVarDoesEntityHaveTag, stuname.STUConfigVarGetCurPvPPhase} {
					if strings.Contains(r, class) {
						t.Errorf("%s: made entity reads %s as null: %s", c.hero, class, r)
					}
				}
			}
		})
	}
}
