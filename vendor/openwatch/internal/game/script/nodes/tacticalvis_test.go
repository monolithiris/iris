// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// volumes is a map of three volumes along x: x < 0 is volume 0, 0 <= x < 10 volume 1, 10 <= x < 20 volume 2 (off the main islands),
// beyond in none. Volume 0 sees volume 1 by 0.5 and volume 2 by 0.01.
type volumes struct{}

func (volumes) TacticalVolumeID(at expr.Vec3) (int, bool) {
	switch {
	case at.X < 0:
		return 0, true
	case at.X < 10:
		return 1, true
	case at.X < 20:
		return 2, true
	}
	return 0, false
}

func (volumes) VolumeVisibility(from, to int) (float64, bool) {
	switch {
	case from == 0 && to == 1:
		return 0.5, true
	case from == 0 && to == 2:
		return 0.01, true
	}
	return 0, false
}

func (volumes) MainIslandVolume(id int) bool { return id != 2 }
func (volumes) HasVolumes() bool             { return true }

// Catches: StatePathGoal_TacticalVisibility read by line traces on a map that holds its volumes' visibility, or its inputs
// m_failNonMainIslandVolumes, m_preferenceAdjustPerVolumeOrEntity and m_visibilityToVolumeIDs not read. With 0x0D1C n61's numbers
// (minimum 0.05, adjust 20, fail off the main islands; max 80, min 0): a candidate one source sees by 0.5 loses 20, one in the
// source's own volume loses 20, two sources that see it take 40, a candidate off the main islands or in no volume fails.
func TestTheVisibilityGoalReadsTheVolumesOfTheData(t *testing.T) {
	fields := map[string]expr.Value{"m_minimumVisibilityValue": 0.05, "m_preferenceAdjustPerVolumeOrEntity": 20, fieldMinPreference: 0.0,
		fieldMaxPreference: 80.0, "m_failNonMainIslandVolumes": true, "m_visibilityToVolumeIDs": expr.Array{0}}
	read := func(name string) expr.Value { return fields[name] }
	goal, ok := tacticalGoalOf(volumes{}, nil, read, []expr.Vec3{{X: -5}})
	if !ok {
		t.Fatal("a world with volumes: the goal not read by them")
	}
	for _, c := range []struct {
		x       float64
		want    float64
		refused bool
	}{{5, 40, false}, {-1, 40, false}, {15, 0, true}, {30, 0, true}} {
		got, refused := goal.score(expr.Vec3{X: c.x})
		if refused != c.refused || !refused && got != c.want {
			t.Errorf("x %v: preference %v refused %v, want %v refused %v", c.x, got, refused, c.want, c.refused)
		}
	}
	fields["m_failNonMainIslandVolumes"] = false
	fields["m_visibilityToVolumeIDs"] = nil
	goal, _ = tacticalGoalOf(volumes{}, nil, read, []expr.Vec3{{X: -5}})
	if got, refused := goal.score(expr.Vec3{X: 15}); refused || got != 80 {
		t.Errorf("volume 2, seen by 0.01 under the minimum: %v refused %v, want 80", got, refused)
	}
	if got, _ := goal.score(expr.Vec3{X: 5}); got != 60 {
		t.Errorf("volume 1, seen by 0.5 from one source: %v, want 60", got)
	}
}
