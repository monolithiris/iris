// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/world"
)

// Catches: a shield-only hit that reaches health or armour, or keeps more of itself than the shields held (after
// commit 5f7c0120).
func TestAShieldOnlyHitLeavesHealthAndArmourWhole(t *testing.T) {
	t.Parallel()
	v := NewVitals(1, 200, 100, 75)
	shields := &[3]bool{world.ShieldsPool: true}
	if got := v.damageIn(10000, shields); got != 75 {
		t.Errorf("the shields lost %v of a hit of 10000, want the 75 they held", got)
	}
	if v.Now[world.HealthPool] != 200 || v.Now[world.ArmourPool] != 100 || v.Now[world.ShieldsPool] != 0 {
		t.Errorf("pools %v after the hit, want health 200 and armour 100 whole and no shields", v.Now)
	}
	if got := v.damageIn(50, shields); got != 0 {
		t.Errorf("a second hit took %v from shields that are gone", got)
	}
}
