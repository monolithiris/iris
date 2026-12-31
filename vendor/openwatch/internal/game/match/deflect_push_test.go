// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// Catches: a deflected shot that pushes a body once for each pellet, or as its first shooter's push. Ashe fires Coach Gun
// (0x1513 n41: 15 pellets, top speed 20 m/s) into Genji's Deflect, and Genji aims at her teammate, straight to Ashe's side:
// the teammate is pushed once, away from Genji, not the way Ashe aimed.
func TestADeflectedCoachGunPushesOnceAndAwayFromTheDeflector(t *testing.T) {
	s := newSceneTuned(t, [2]int{1, 2}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 2})) },
		sceneHero{"Genji", empHero(t, "Genji"), 0}, sceneHero{"Ashe", empHero(t, "Ashe"), 1}, sceneHero{"Ana", empHero(t, "Ana"), 1})
	genji, ashe, ana := s.order[0], s.order[1], s.order[2]
	s.placeFrom(genji, genji, [3]float64{0, 0, 30})
	s.placeFrom(ashe, genji, [3]float64{0, 0, 5})
	s.placeFrom(ana, genji, [3]float64{7, 0, 0})
	at := func(from, to *Player, buttons int) func(int) input {
		p := to.mover.Position
		p[1]++
		yaw, pitch, _ := toward(from, p)
		return steady(input{yaw: yaw, pitch: pitch, held: true, buttons: buttons})
	}
	step := func(seconds float64, genjis, ashes int) {
		s.drive(seconds, actor{genji, at(genji, ana, genjis)}, actor{ashe, at(ashe, genji, ashes)}, actor{ana, steady(input{})})
	}
	step(1.5, 0, 0)
	step(0.3, zBtnE, 0)
	health := healthOf(s, ana)
	away := [2]float64{ana.mover.Position[0] - genji.mover.Position[0], ana.mover.Position[2] - genji.mover.Position[2]}
	fastest := [3]float64{}
	speed := func(v [3]float64) float64 { return math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]) }
	for i := range 60 {
		shot := 0
		if i < 3 {
			shot = btnShift
		}
		step(0.016, 0, shot)
		if v := ana.mover.Velocity; speed(v) > speed(fastest) {
			fastest = v
		}
	}
	if healthOf(s, ana) >= health {
		t.Fatal("the deflected shot did not hit")
	}
	if got := speed(fastest); got < 5 || got > 20.5 {
		t.Errorf("the push was %.1f m/s, want one push of at most 20", got)
	}
	along := (fastest[0]*away[0] + fastest[2]*away[1]) / math.Hypot(away[0], away[1]) / math.Hypot(fastest[0], fastest[2])
	if along < 0.99 {
		t.Errorf("the push %.1f is not away from the deflector, %.1f", fastest, away)
	}
}
