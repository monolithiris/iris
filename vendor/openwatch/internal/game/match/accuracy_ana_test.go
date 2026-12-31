// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

func TestBioticRifleAccuracyCountsHealthAuraHits(t *testing.T) {
	t.Parallel()
	for _, shot := range []struct {
		name   string
		scoped bool
		team   int
		hurt   bool
		yaw    int
		hit    int
	}{
		{name: "unscoped enemy", team: 1, hit: 1},
		{name: "unscoped hurt ally", hurt: true, hit: 1},
		{name: "unscoped full ally"},
		{name: "unscoped empty air", team: 1, yaw: 8192},
		{name: "scoped enemy", scoped: true, team: 1, hit: 1},
		{name: "scoped hurt ally", scoped: true, hurt: true, hit: 1},
		{name: "scoped full ally", scoped: true},
		{name: "scoped empty air", scoped: true, team: 1, yaw: 8192},
	} {
		t.Run(shot.name, func(t *testing.T) {
			sizes := [2]int{2, 1}
			game := practice(sizes)
			s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = stageLibrary(t, game) },
				sceneHero{"Ana", guidname.HeroAna, 0}, sceneHero{"Target", guidname.HeroZarya, shot.team})
			ana, target := s.order[0], s.order[1]
			outOfSpawnRoom(ana)
			here := ana.mover.Position
			target.mover.Relocate([3]float64{here[0], here[1], here[2] + 3})
			scope := 0
			if shot.scoped {
				scope = btnSecondary
			}
			s.drive(0.5, actor{ana, steady(input{buttons: scope, held: true, yaw: shot.yaw})})
			if shot.hurt {
				s.a.m.combat.VitalsOf(target).Damage(100)
			}
			healthBefore := healthOf(s, target)
			s.drive(0.02, actor{ana, steady(input{buttons: scope | btnPrimary, held: true, yaw: shot.yaw})})
			s.drive(1.2, actor{ana, steady(input{buttons: scope, held: true, yaw: shot.yaw})})
			if delta := healthOf(s, target) - healthBefore; (shot.hit == 0 && delta != 0) ||
				(shot.hit > 0 && shot.team == 0 && delta <= 0) || (shot.hit > 0 && shot.team == 1 && delta >= 0) {
				t.Fatalf("target health changed by %v", delta)
			}
			r := ana.Stats().OfHero(guidname.HeroAna)
			if fired, hit := r.Shots(); fired != 1 || hit != shot.hit {
				t.Errorf("weapon shots fired %d, hit %d, want 1 fired and %d hit", fired, hit, shot.hit)
			}
			if accuracy := r.Value(guidname.StatWeaponAccuracy); accuracy != float64(shot.hit) {
				t.Errorf("weapon accuracy %v, want %d", accuracy, shot.hit)
			}
			var scopeFired, scopeHit, scopeBest uint64 = 0x086000000000040F, 0x0860000000000410, 0x0860000000000415
			if shot.scoped {
				scopeFired, scopeHit, scopeBest = 0x0860000000000217, 0x0860000000000216, 0x0860000000000378
			}
			if fired, hit := r.Value(scopeFired), r.Value(scopeHit); fired != 1 || hit != float64(shot.hit) {
				t.Errorf("scope shots fired %v, hit %v, want 1 fired and %d hit", fired, hit, shot.hit)
			}
			if shot.hit == 0 {
				return
			}
			const missYaw = 8192
			s.drive(0.02, actor{ana, steady(input{buttons: scope | btnPrimary, held: true, yaw: missYaw})})
			s.drive(1.2, actor{ana, steady(input{buttons: scope, held: true, yaw: missYaw})})
			_, bests, _ := r.Career()
			if got := bests[scopeBest]; got != 0.5 {
				t.Errorf("scope accuracy best in game after one hit and one miss is %v, want 0.5", got)
			}
			if got := bests[guidname.StatWeaponAccuracyBest]; got != 0.5 {
				t.Errorf("weapon accuracy best in game after one hit and one miss is %v, want 0.5", got)
			}
		})
	}
}
