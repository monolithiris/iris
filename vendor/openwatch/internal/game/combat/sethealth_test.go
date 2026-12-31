// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/world"
)

// Set Player Health (STUStatescriptActionSetHealth, 0x2A32) puts the pools together at the amount: a raise fills health, then
// armour, then shields, each to its maximum; a lowering takes shields, then armour, then health, with no armour block.
// Catches: the set taken as a heal or a hit by the amount (a body at 100 set to 150 at 250), the armour block applied to a
// lowering (a set to 100 left at 105), or a raise past the maximum.
func TestSetTotalPutsThePoolsAtTheAmount(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name        string
		damage, set float64
		want        [3]float64 // health, armour, shields
	}{
		{"lowered from full", 0, 100, [3]float64{100, 0, 0}},
		{"lowered into health", 0, 50, [3]float64{50, 0, 0}},
		{"raised from nothing", 280, 150, [3]float64{100, 50, 0}},
		{"raised past the most", 280, 1000, [3]float64{100, 50, 50}},
		{"set where it is", 0, 200, [3]float64{100, 50, 50}},
	} {
		v := NewVitals(0x101, 100, 50, 50)
		v.Damage(c.damage)
		v.SetTotal(c.set)
		got := [3]float64{v.Now[world.HealthPool], v.Now[world.ArmourPool], v.Now[world.ShieldsPool]}
		if got != c.want {
			t.Errorf("%s: pools (health, armour, shields) %v, want %v", c.name, got, c.want)
		}
	}
}
