// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// moiraBeamFrame fails when the snapshot the clients are told has the beam on its target (0F76 n56 s25, ends at #375[0]) with
// no target in the list: the client's beam tick draws a ribbon with no end entity and no end point to the world's 0,0,0.
func moiraBeamFrame(t *testing.T, a *bench, m *Player, when string) (on bool) {
	t.Helper()
	snap := a.m.combat.Observers().SnapshotOf(m)
	id := -1
	for _, inst := range m.bodyScript.Comp.Instances() {
		if inst.Graph.Index == 0x0F76 {
			id = inst.ID
		}
	}
	state, _ := snap.States.Get(driver.StateKey{id, 25})
	if !state.Active {
		return false
	}
	list, _ := snap.Vars.Get(driver.VarKey{id, 375})
	if got, ok := list.Value.(expr.Array); !ok || len(got) == 0 {
		t.Fatalf("%s: the beam's state is on with #375 = %v", when, list.Value)
	}
	return true
}

// A target lost by range or by death leaves the beam and its list in one frame. The swing of the ribbon to the map's origin the
// client shows on a range loss (run 20261102-190359-mo2_lost-run) is the client's own: it empties its own list on the same frame
// (desync.csv, v01770009 L0 predicted and told), and its BooleanSwitch n204 re-evaluates deferred, after that write.
func TestMoirasBeamLeavesItsListAndStateInOneFrame(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"range", "death"} {
		a, m, ally, enemy := moiraVersus(t, [3]float64{0, 0, 8}, nil)
		aside(a, m, ally)
		hold(a, 30, 0x02, m, ally, enemy)
		if !moiraBeamFrame(t, a, m, how+" before") {
			t.Fatalf("%s: half a second of the beam has no lock on the enemy 8 m ahead", how)
		}
		if how == "range" {
			enemy.mover.Relocate([3]float64{m.mover.Position[0] + 40, m.mover.Position[1], m.mover.Position[2]})
		} else {
			v := a.m.combat.VitalsOf(enemy)
			v.Damage(v.Total() - 1)
			enemy.bodyScript.SetHealth(v.Total(), v.MostTotal())
		}
		ended := false
		for i := 0; i < 40 && !ended; i++ {
			everyone(a, m, 0x02, 0, ally, enemy)
			ended = !moiraBeamFrame(t, a, m, fmt.Sprintf("%s frame %d", how, i))
		}
		if !ended {
			t.Fatalf("%s: the beam still holds its target after 40 frames", how)
		}
	}
}
