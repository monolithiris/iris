// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: a projectile whose impact names a pierce count (m_numImpactsWithoutDestroyingSelf, combat.HitDef.Pierce) finishing at its first body.
// Reinhardt's Fire Strike (its impact's count 999 in the install) passes the nearer enemy and hits the one behind them too.
func TestReinhardtsFireStrikeHitsTwoEnemiesInALine(t *testing.T) {
	t.Parallel()
	const (
		reinhardt uint64 = guidname.HeroReinhardt
		winston   uint64 = guidname.HeroWinston
	)
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Reinhardt", reinhardt, 0}, sceneHero{"Winston", winston, 1}, sceneHero{"Winston", winston, 1})
	r, near, far := s.order[0], s.order[1], s.order[2]
	s.placeFrom(r, r, [3]float64{0, 0, 30})
	s.placeFrom(near, r, [3]float64{0, 0, 6})
	s.placeFrom(far, r, [3]float64{0, 0, 11})
	nearBefore, farBefore := healthOf(s, near), healthOf(s, far)
	s.drive(0.4, actor{r, steady(input{buttons: zBtnE})}, actor{near, steady(input{})}, actor{far, steady(input{})})
	s.drive(1.5, actor{r, steady(input{})}, actor{near, steady(input{})}, actor{far, steady(input{})})
	if lost := nearBefore - healthOf(s, near); lost <= 0 {
		t.Fatalf("the nearer enemy took no damage from Fire Strike")
	}
	if lost := farBefore - healthOf(s, far); lost <= 0 {
		t.Fatalf("the enemy behind the nearer one took no damage: Fire Strike stopped at its first body")
	}
}
