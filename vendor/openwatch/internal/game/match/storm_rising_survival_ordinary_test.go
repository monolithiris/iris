// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"testing"

	"openwatch/internal/game/script/expr"
)

// This checkpoint reproduces an Assassin remaining alive below the distillery floor while the survival stays at
// 0x1B54 n13. The prefix is assisted, as documented by newStormOrdinaryCheckpoint.
func TestStormRisingsSurvivalIsPlayedByOrdinaryCommands(t *testing.T) {
	if os.Getenv("OPENWATCH_TEST_STORM_SURVIVAL") != "1" {
		t.Skip("set OPENWATCH_TEST_STORM_SURVIVAL=1 to run the distillery survival checkpoint")
	}
	r := newStormOrdinaryCheckpoint(t, 3)
	if end := r.play(400, 3); end.stage < 4 {
		if inst := r.a.m.mode.Comp.Running(0x1B54); inst != nil {
			for _, id := range []int{19009, 19083, 19193, 19195, 21130} {
				if value := inst.FindVar(expr.InstanceScope, id, false); value != nil {
					t.Logf("survival 0x1B54 #%d = %v", id, value.Value())
				}
			}
			for _, state := range inst.States() {
				if state.Active {
					t.Logf("survival 0x1B54 active node %d %s", state.Node.Pos, state.Node.Class)
				}
			}
		}
		if waves := r.a.m.waves; waves != nil {
			for _, member := range waves.spawning.units {
				t.Logf("survival spawn family %016X member %08X cost %d", member.family, member.body, member.cost)
			}
		}
		t.Fatalf("the survival did not end: %+v", end)
	}
}
