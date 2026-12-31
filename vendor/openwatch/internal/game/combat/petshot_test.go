// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/stats"
)

// petShooter is a shooter with no client and numbers of its own.
type petShooter struct {
	shooterOf
	numbers *stats.Record
}

func (s petShooter) Connected() bool            { return false }
func (s petShooter) Script() *driver.BodyScript { return nil }
func (s petShooter) Stats() *stats.Record       { return s.numbers }

// Catches: a strike on a pet's body recorded twice in the pet's attacks (petShot, then petHurt, which every hit on a pet goes
// through, a graph's package too), so the damage the pet's attacks hold from the shooter, which assists and the TargetSelectors
// read (DamageFrom), was twice what was dealt. One record stands: petHurt's.
func TestAStrikeOnAPetIsRecordedOnce(t *testing.T) {
	t.Parallel()
	pet := Target{Entity: 9, Team: 1, Feet: Vec{0, 0, 5}, Pet: true, PetScript: func() *driver.BodyScript { return nil }}
	combat := &Combat{cfg: Config{Arena: madeArena{made: pet}}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}, now: 1}
	v := NewVitals(9, 600, 0, 0)
	combat.vitals[9] = v
	shooter := petShooter{shooterOf: shooterOf{team: 0}, numbers: stats.NewRecord()}
	combat.petShot(shooter, pet, v, 30, false, 0, Package{}, nil, false)
	if got := v.DamageFrom(shooter.Body(), 1); got != 30 {
		t.Errorf("the pet's attacks hold %v from the shooter, want the 30 dealt", got)
	}
}
