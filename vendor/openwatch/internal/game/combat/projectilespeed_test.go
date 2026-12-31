// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// TestProjectileSpeedSettingScalesTheFlight: the owner's entity variable 0x2536 (hero setting Projectile Speed; 0015 n72 ->
// n73 hands it to the engine) multiplies the volley's speed. Client: the spawn record looks the owner's
// 0x2536 up, reads it with default 1 and multiplies the record's +0x48 by it (0x2565 gravity the same
// , +0x20). So a shot flies a set distance in half the time at 2.0 and in twice the time at 0.5. Pharah's rocket
// volley (graph 0x23 n8, m_projectileSpeed 35).
func TestProjectileSpeedSettingScalesTheFlight(t *testing.T) {
	t.Parallel()
	g := scripttest.Graphs(t).Graph(0x23)
	if g == nil {
		t.Fatal("no graph 23")
	}
	flight := func(scale any) Flight {
		c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
		if scale != nil {
			c.Set(projectileSpeedSetting, scale)
		}
		inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		return ReadFlight(inst.NodeState(g.Node(8)))
	}
	base := flight(nil)
	if base.Speed <= 0 {
		t.Fatalf("rocket volley speed %v, want > 0", base.Speed)
	}
	const distance = 20.0
	for _, tc := range []struct {
		scale float64
		time  float64 // the time to fly distance, as a share of the default's
	}{{1, 1}, {2, 0.5}, {0.5, 2}} {
		f := flight(tc.scale)
		got := (distance / f.Speed) / (distance / base.Speed)
		if math.Abs(got-tc.time) > 1e-6 {
			t.Errorf("Projectile Speed %v: speed %v (default %v), flight time x%v, want x%v", tc.scale, f.Speed, base.Speed, got, tc.time)
		}
	}
}
