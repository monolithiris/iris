// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strconv"
	"strings"
	"testing"
)

// Catches: a healing volley's direct heal dropped on the ally it hits (only the package's aura put). Moira's Biotic Grasp
// spray (0F76 n19) is a volley whose package is the healing kind (m_behavior 0), amount #420 = 3.5 a projectile at
// #12163 = 20 a second, relation bytes Allies 1 Enemies 0, aura 0x2C8 (the 10B4/10B3 lingering heal, 35 once the spray
// stops). Held 2 s on a teammate 250 under 6 m ahead (os1Run), the teammate gains the hits' 3.5 each on top of the linger;
// with the aura alone it gained 35.
func TestAHealingVolleyHealsTheAllyItHits(t *testing.T) {
	t.Parallel()
	out, _ := os1Run(t, heroGUID(t, testDeps(t), "Moira"), 20, btnPrimary, true, false, true, 0)
	row := strings.Split(out, ",") // target, pitch, foe_loss, ally_gain, self_hp, self_move, target_move, made, ...
	gain, err := strconv.ParseFloat(row[3], 64)
	if err != nil {
		t.Fatalf("row %v: %v", row, err)
	}
	hits := strings.Count(row[7], "1C70") // the spray's projectiles, one per 1/20 s
	if hits < 30 {
		t.Fatalf("%d spray projectiles in 2 s, want about 40", hits)
	}
	// the direct heal is 3.5 a hit (the last few still in flight); the 35 linger runs only 0.2 s after the last hit
	// the teammate starts 250 under (os1Run), so the heal stops at full health
	want := min(3.5*float64(hits-6), 250-1)
	if gain < want || gain > 3.5*float64(hits)+35+1 {
		t.Fatalf("ally gained %.1f from %d spray hits, want 3.5 a hit (aura linger 35 at most on top)", gain, hits)
	}
}
