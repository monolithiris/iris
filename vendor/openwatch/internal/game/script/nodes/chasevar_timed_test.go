// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// TestChaseTimedRealInstances: the stock timer rule on real ChaseVar instances (gdump.sh).
func TestChaseTimedRealInstances(t *testing.T) {
	t.Parallel()
	dynamic := data.Object{"$": "STUConfigVarDynamic"}
	expression := data.Object{"$": stuname.STUConfigVarExpressionTyped}
	cfgInt := data.Object{"$": "STUConfigVarInt"}
	cases := []struct {
		name          string
		rate          float64
		rateCfg, dest any
		want          bool
	}{
		{"Roadhog hook head 0x1C8 n136", 0.5, expression, dynamic, false},
		{"0x5A n26 Int rate 1, Int destination 100", 1, cfgInt, cfgInt, true},
		{"0x15 n46 no rate, Int destination 0", 1, nil, cfgInt, true},
		{"constant rate under 1.19e-5", 1e-5, cfgInt, cfgInt, false},
	}
	for _, c := range cases {
		if got := chaseTimed(c.rate, c.rateCfg, c.dest); got != c.want {
			t.Errorf("%s: timed %v, want %v", c.name, got, c.want)
		}
	}
}
