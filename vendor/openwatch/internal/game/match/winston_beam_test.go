// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: Winston's Tesla Cannon hurting only one of two enemies in its cone. His primary's TrackTargets (01B:FE n44/n45
// near, n58/n59 far) list every enemy in range in #375, and the ModifyHealth under them (n74/n75, m_healthPoolOwner = #375) runs
// on each entity of the list (nodes/pickups.go targets()).
func TestWinstonsBeamHurtsBothEnemiesInItsCone(t *testing.T) {
	t.Parallel()
	const winston uint64 = guidname.HeroWinston
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Winston", winston, 0}, sceneHero{"Left", tankHero, 1}, sceneHero{"Right", tankHero, 1})
	w, left, right := s.order[0], s.order[1], s.order[2]
	s.placeFrom(w, w, [3]float64{0, 0, 30})
	s.placeFrom(left, w, [3]float64{-1, 0, 4})
	s.placeFrom(right, w, [3]float64{1, 0, 4})
	leftBefore, rightBefore := healthOf(s, left), healthOf(s, right)
	s.drive(1, actor{w, steady(input{buttons: btnPrimary, held: true})}, actor{left, steady(input{})}, actor{right, steady(input{})})
	lostLeft, lostRight := leftBefore-healthOf(s, left), rightBefore-healthOf(s, right)
	t.Logf("a second of the beam took %.1f (left) and %.1f (right)", lostLeft, lostRight)
	if lostLeft <= 0 || lostRight <= 0 {
		t.Fatalf("the beam hurt left %.1f, right %.1f: want both enemies in its cone hurt", lostLeft, lostRight)
	}
}
