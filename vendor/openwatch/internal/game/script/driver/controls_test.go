// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// Mercy's controls (hero 0x02E0000000000004 in 0x0CA0000000000126): 0x1E48 a bool (default true), 0x256E a float
// (default 1.0); Reinhardt-style common 0x1DE9 bool default false. A saved setting's key carries the identifier's
// index in its low 16 bits and a group index in the high 16, the value's low 32 bits are the setting.
func TestControlValueTakesThePlayersSavedSetting(t *testing.T) {
	t.Parallel()
	toggle := graph.Control{ID: 0x1E48, Default: 1}
	sens := graph.Control{ID: 0x256E, Float: true, Default: 1}
	common := graph.Control{ID: 0x1DE9, Default: 0}
	saved := controlSettings(map[uint32]uint64{
		0x00E01E48: 0,                              // Guardian Angel toggle off
		0x00E0256E: uint64(math.Float32bits(0.45)), // a float setting at 0.45
		0x00E11DE9: 1,                              // a common bool on
		0x00E07F6F: 238,                            // a setting no control names (ally colour)
	})
	cases := []struct {
		c    graph.Control
		want expr.Value
	}{
		{toggle, false},
		{sens, expr.F32(float64(float32(0.45)))},
		{common, true},
	}
	for _, tc := range cases {
		if got := controlValue(tc.c, saved); got != tc.want {
			t.Errorf("control %#x = %v, want %v (saved)", tc.c.ID, got, tc.want)
		}
	}
	// no saved settings: the defaults
	for _, tc := range []struct {
		c    graph.Control
		want expr.Value
	}{{toggle, true}, {sens, expr.F32(1)}, {common, false}} {
		if got := controlValue(tc.c, controlSettings(nil)); got != tc.want {
			t.Errorf("control %#x = %v, want default %v", tc.c.ID, got, tc.want)
		}
	}
}
