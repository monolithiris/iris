// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// TestTorbjornsKitSticksOnlyOnAFloorOfAtMost45Degrees reads TorbjÃ¶rn's turret volley (graph 0x16C5 n3, the thrown kit): its
// thresholds m_ceilingContactYOverride/m_floorContactYOverride are null, so the client's spawn record takes -/+0.70710677, its stick
// block sticks on category 2 only (m_stickToFloor) with offsets 0 and its bounce block bounces on categories 0 and 1 (m_allowCeilingRicochets,
// m_allowWallRicochets). So the kit sticks, and the turret stands, on a floor or a slope of at most 45 degrees, at the hit point to the
// millimetre, and bounces off a steeper slope, a wall and a ceiling. Catches: the old 0 default (a 60-degree slope took the
// kit, a ceiling at y -0.5 did too when y > 0 was category 2 and walls of y 0 fell in category 0).
func TestTorbjornsKitSticksOnlyOnAFloorOfAtMost45Degrees(t *testing.T) {
	t.Parallel()
	g := scripttest.Graphs(t).Graph(0x16C5)
	if g == nil {
		t.Fatal("no graph 16C5")
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	f := ReadFlight(inst.NodeState(g.Node(3)))
	if f.Stick == nil || f.Bounce == nil {
		t.Fatalf("kit volley: stick %v bounce %v, want both blocks", f.Stick, f.Bounce)
	}
	if math.Abs(f.High-0.70710677) > 1e-6 || math.Abs(f.Low+0.70710677) > 1e-6 {
		t.Fatalf("thresholds low %v high %v, want -/+0.70710677", f.Low, f.High)
	}
	if f.Stick.WorldOffset != 0 || f.Stick.Along != 0 {
		t.Errorf("stick offsets %v/%v, want 0/0 (the turret stands at the hit point)", f.Stick.WorldOffset, f.Stick.Along)
	}
	for _, tc := range []struct {
		name    string
		degrees float64 // surface tilt from level; 180 is a ceiling
		sticks  bool
	}{
		{"floor", 0, true}, {"30-degree slope", 30, true}, {"44-degree slope", 44, true}, {"46-degree slope", 46, false},
		{"60-degree slope", 60, false}, {"wall", 90, false}, {"overhang", 120, false}, {"ceiling", 180, false},
	} {
		y := math.Cos(tc.degrees * math.Pi / 180)
		hit := rocketHit{normal: Vec{math.Sin(tc.degrees * math.Pi / 180), y, 0}, category: f.Category(y)}
		if got := f.sticksOn(hit, 0); got != tc.sticks {
			t.Errorf("%s (normal y %.3f, category %d): sticks %v, want %v", tc.name, y, hit.category, got, tc.sticks)
		}
		if got := f.bouncesOn(hit); got == tc.sticks {
			t.Errorf("%s: bounces %v, want %v", tc.name, got, !tc.sticks)
		}
	}
}
