// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
)

func TestBioticGrenadeCreditsItsCasterForExtraHealing(t *testing.T) {
	t.Parallel()
	const healingAmplified = 0x086000000000069C
	const healingAmplifiedBest = 0x086000000000069F
	for _, tc := range []struct {
		name    string
		rifle   bool
		missing float64
		healed  float64
		extra   float64
	}{
		{name: "uncapped rifle heal", rifle: true, missing: 150, healed: 105, extra: 35},
		{name: "partially capped", missing: 90, healed: 90, extra: 20},
		{name: "capped at base healing", missing: 60, healed: 60},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sizes := [2]int{3, 1}
			s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = stageLibrary(t, practice(sizes)) },
				sceneHero{"Grenade", guidname.HeroAna, 0}, sceneHero{"Rifle", guidname.HeroAna, 0},
				sceneHero{"Ally", guidname.HeroZarya, 0})
			caster, shooter, ally := s.order[0], s.order[1], s.order[2]
			outOfSpawnRoom(caster)
			here := caster.mover.Position
			shooter.mover.Relocate([3]float64{here[0], here[1], here[2] - 3})
			ally.mover.Relocate([3]float64{here[0], here[1], here[2] + 3})
			casterIdle, shooterIdle, allyIdle := actor{caster, steady(input{})}, actor{shooter, steady(input{})}, actor{ally, steady(input{})}
			s.drive(0.2, casterIdle, shooterIdle, allyIdle)
			vitals := s.a.m.combat.VitalsOf(ally)
			vitals.Damage(150)
			s.drive(0.05, actor{caster, steady(input{buttons: btnAbility2, held: true})}, shooterIdle, allyIdle)
			s.drive(1.0, casterIdle, shooterIdle, allyIdle)
			if !runsGraph(ally, 0x0B99) {
				t.Fatal("Biotic Grenade did not start its teammate effect")
			}
			vitals.Heal(1000)
			vitals.Damage(tc.missing)
			before := healthOf(s, ally)
			// Ana's ordinary rifle heal is 70. B99 n8 gives healing taken a factor of 1.5.
			if tc.rifle {
				s.drive(0.10, casterIdle, actor{shooter, steady(input{buttons: btnPrimary, held: true})}, allyIdle)
				s.drive(1.0, casterIdle, shooterIdle, allyIdle)
			} else {
				// A single heal measures the cap independently of the rifle's ticks.
				s.a.m.combat.HealEntity(ally.Body(), 70)
				s.drive(0.1, casterIdle, shooterIdle, allyIdle)
			}
			if got := healthOf(s, ally) - before; got != tc.healed {
				t.Fatalf("ally healed %v, want %v", got, tc.healed)
			}
			for _, stat := range []uint64{healingAmplified, healingAmplifiedBest} {
				if got := caster.Stats().Value(stat); math.Abs(got-tc.extra) > 1e-4 {
					t.Errorf("grenade caster stat %#x = %v, want %v", stat, got, tc.extra)
				}
				if got := shooter.Stats().Value(stat); got != 0 {
					t.Errorf("rifle shooter stat %#x = %v, want 0", stat, got)
				}
			}
		})
	}
}
