// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/stu/stuname"
)

// Catches: the critical multiplier read from m_damageClass or only from a
// written m_critScalarOverride above 1, where the volleys that crit write no m_critScalarOverride (the head's crit table: 05C:15, 2;
// 05C:39, 4 on 0x1EBB's second region), the ones that cannot write 1, and Widowmaker's scoped shot scales the table by
// m_critDamageScalar 1.25 (2.5x).
func TestTheCriticalMultiplierComesFromTheBodyTableAndTheVolley(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		fields map[string]float64
		table  float64
		want   float64
	}{
		{"Widowmaker scoped (" + stuname.M_critDamageScalar + " 1.25, no " + stuname.M_critScalarOverride + ")", map[string]float64{stuname.M_critDamageScalar: 1.25, stuname.M_damageClass: 2}, 2, 2.5},
		{"Cassidy's revolver (writes none, prop level -1)", map[string]float64{stuname.M_damageClass: -1}, 2, 2},
		{"Cassidy's revolver on a x4 region", map[string]float64{stuname.M_damageClass: -1}, 4, 4},
		{"Soldier's rifle, visor var 2", map[string]float64{stuname.M_critScalarOverride: 2, stuname.M_damageClass: 2}, 2, 2},
		{"a rocket launcher that cannot crit (writes 1, prop level 2)", map[string]float64{stuname.M_critScalarOverride: 1, stuname.M_damageClass: 2}, 4, 1},
		{"a cannot-crit volley keeps 1 under a scale", map[string]float64{stuname.M_critScalarOverride: 1, stuname.M_critDamageScalar: 1.25}, 2, 1},
		{"an unset scale (0) leaves the table", map[string]float64{stuname.M_critDamageScalar: 0}, 2, 2},
		{"an unwritten var (-1) takes the table", map[string]float64{stuname.M_critScalarOverride: -1}, 4, 4},
		{"a head with no crit info does not crit", nil, 0, 1},
	} {
		value := fields(c.fields)
		h := &HitDef{CritOverride: value(stuname.M_critScalarOverride), CritScale: value(stuname.M_critDamageScalar)}
		if got := h.Critical(c.table); got != c.want {
			t.Errorf("%s: critical %v, want %v", c.name, got, c.want)
		}
	}
}
