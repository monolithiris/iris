// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// tacticalWorld is a world that looks tactical volumes up: a place with x below 0 is in volume 7, the rest in none.
type tacticalWorld struct{ runtime.BaseWorld }

func (*tacticalWorld) TacticalVolumeID(at expr.Vec3) (int, bool) { return 7, at.X < 0 }

// Catches: STUStatescriptStateTrackFlowProgress's m_out_tacticalVolumeId never written (0x0D28 n109, 0x100B n87, 0x197B n66 into
// #8740): the tracker writes the tactical volume of its m_out_position, the nearest of m_fromPositions, and nothing when that place is
// in no volume.
func TestTheFlowTrackerWritesItsPlacesTacticalVolume(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		from expr.Vec3
		want expr.Value
	}{{expr.Vec3{X: -4}, 7}, {expr.Vec3{X: 4}, nil}} {
		_, inst := rigOn(t, &tacticalWorld{}, []int{0}, node(0, 0, "STUStatescriptStateTrackFlowProgress", `, "m_flowGoalPoint": `+vec3Cfg(0, 0, 10)+
			`, "m_fromPositions": `+dynamicVar(8892)+`, "m_out_position": `+dynamicVar(8741)+`, "m_out_tacticalVolumeId": `+dynamicVar(8740)))
		writeVar(inst, 8892, c.from)
		inst.State(0).Begin(0)
		var got expr.Value
		if v := inst.FindVar(expr.InstanceScope, 8740, false); v != nil {
			got = v.Value()
		}
		if got != c.want {
			t.Errorf("from %v: the volume output %v, want %v", c.from, got, c.want)
		}
	}
}
