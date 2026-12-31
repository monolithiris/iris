// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a made entity's graphs reading its maximum health (STUConfigVarGetEntityCombinedMaxHealth {m_entity}, client evaluator
// : the health component's maximum) as null. Torbjorn's turret 1688 n70 (health / maximum <= 0.5 && !dead) picks
// the damaged look n72 s31 (effect 030..3A3, smoke) with it; the server log said "the server has no answer (null)".
func TestAMadeEntityReadsItsMaximumHealth(t *testing.T) {
	t.Parallel()
	turret := &Entity{ID: 7, HasPools: true, Pools: [3]float64{200, 50, 0}}
	w := &entityWorld{set: &Set{byID: map[uint32]*Entity{7: turret}}, entity: turret}
	cfg := expr.Config{"$": stuname.STUConfigVarGetEntityCombinedMaxHealth, "m_entity": expr.Config{"$": stuname.STUConfigVarGetOwner}}
	if got := w.Native(cfg, nil); got != expr.F32(250) {
		t.Errorf("the turret's maximum health = %v, want 250 (the three lists' maxima)", got)
	}
}

// Catches (nl7 e2e census): a made entity asking its own maximum health at its creation, before its HealthPool state gave it
// a health component (0636 n65), reading null: writes 0 for a held entity without the component and
// for an invalid id; only an id that names no held entity fails without a write.
func TestAMadeEntityWithoutPoolsReadsAMaximumOfZero(t *testing.T) {
	t.Parallel()
	bare := &Entity{ID: 8}
	w := &entityWorld{set: &Set{byID: map[uint32]*Entity{8: bare}}, entity: bare}
	cfg := expr.Config{"$": stuname.STUConfigVarGetEntityCombinedMaxHealth, "m_entity": expr.Config{"$": stuname.STUConfigVarGetOwner}}
	if got := w.Native(cfg, nil); got != expr.F32(0) {
		t.Errorf("maximum health without a health component = %v, want 0", got)
	}
	gone := &entityWorld{set: &Set{byID: map[uint32]*Entity{}}, entity: &Entity{ID: 9}}
	if got := gone.Native(cfg, nil); got != nil {
		t.Errorf("maximum health of an entity no one holds = %v, want null (no write)", got)
	}
}
