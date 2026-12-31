// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// TestEachProjectileOfAVolleyIsAShot: a volley's projectiles are a shot each (counted at launch) and a hit each when they land
// (countHit). Two missed volleys of three and one with two of its three landing is 2 hits in 9 shots, the misses kept.
func TestEachProjectileOfAVolleyIsAShot(t *testing.T) {
	t.Parallel()
	p := newTold(0, 10)
	r := p.Stats()
	for range 9 {
		r.Shot(false)
	}
	for range 2 {
		(&Rocket{Shooter: p, Body: p.Body(), Accuracy: true}).countHit()
	}
	if got := r.Value(guidname.StatWeaponAccuracy); got != 2.0/9 {
		t.Errorf("accuracy %v, want 2/9", got)
	}
}

func TestAProjectileCannotTurnAnotherShotsMissIntoAHit(t *testing.T) {
	t.Parallel()
	p := newTold(0, 10)
	r := p.Stats()
	r.Shot(false)
	r.Shot(false)
	projectile := &Rocket{Shooter: p, Body: p.Body(), Accuracy: true}
	projectile.countHit()
	projectile.countHit()
	if got := r.Value(guidname.StatWeaponAccuracy); got != 0.5 {
		t.Errorf("one projectile hit twice, accuracy %v, want 0.5", got)
	}
}

func TestAReflectedProjectileCannotUseTheDeflectorsMiss(t *testing.T) {
	t.Parallel()
	shooter, deflector := newTold(0, 10), turner{newTold(1, 20)}
	shooter.Stats().Shot(false)
	deflector.Stats().Shot(false)
	r := &Rocket{Shooter: shooter, Body: shooter.Body(), Accuracy: true}
	(&Combat{}).reflect(r, deflector, Vec{0, 0, 1})
	r.countHit()
	if got := deflector.Stats().Value(guidname.StatWeaponAccuracy); got != 0 {
		t.Errorf("the deflector missed their own shot, accuracy %v, want 0", got)
	}
}

func TestAnOldProjectileCannotUseTheNewHerosMiss(t *testing.T) {
	t.Parallel()
	p := newTold(0, 10)
	record := p.Stats()
	record.PlayAs(guidname.HeroPharah)
	record.Shot(false)
	r := &Rocket{Shooter: p, Body: p.Body(), Accuracy: true}
	p.body++
	record.PlayAs(guidname.HeroTracer)
	record.Shot(false)
	r.countHit()
	if got := record.OfHero(guidname.HeroTracer).Value(guidname.StatWeaponAccuracy); got != 0 {
		t.Errorf("Tracer missed her own shot, accuracy %v, want 0", got)
	}
}
