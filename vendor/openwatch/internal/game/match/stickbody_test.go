// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: a sticky projectile not sticking to the body it hits. Tracer's Pulse Bomb (her ultimate) and Echo's Sticky
// Bombs (her secondary fire, button 0x02) carry a stick block whose entity flag is set (m_stickToTarget), so the client's entity hit
// attaches them to the enemy 4 m ahead; the server must hold a stuck rocket
// on that body (what it sends as the state record's stick block).
func TestPulseBombAndStickyBombsStickToTheBodyTheyHit(t *testing.T) {
	t.Parallel()
	const tracer, winston uint64 = guidname.HeroTracer, guidname.HeroWinston
	var echo uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Echo" {
			echo = h.GUID
		}
	}
	for _, c := range []struct {
		name    string
		hero    uint64
		buttons int
		ult     bool
	}{
		{"Tracer's Pulse Bomb", tracer, zBtnUltimate, true},
		{"Echo's Sticky Bombs", echo, 0x02, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
				sceneHero{"Alpha", c.hero, 0}, sceneHero{"Bravo", winston, 1})
			a, e := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(e, a, [3]float64{0, 0, 4})
			if c.ult {
				a.bodyScript.SetUltCharge(a.bodyScript.UltCost())
			}
			s.drive(0.2, actor{a, steady(input{})}, actor{e, steady(input{})})
			s.drive(0.3, actor{a, steady(input{buttons: c.buttons})}, actor{e, steady(input{})})
			for range 20 {
				for _, r := range s.a.m.combat.Rockets() {
					if r.Stuck && r.Carrier == e.Entity() {
						return
					}
				}
				s.drive(0.05, actor{a, steady(input{})}, actor{e, steady(input{})})
			}
			t.Fatalf("no projectile stuck to the enemy body 0x%X", e.Entity())
		})
	}
}

// Catches: a sticky projectile stuck to the shooter's ally. Echo's Sticky Bombs (1C36 n1, impact Allies 0, no aura) fly through the
// ally 4 m ahead and stick to the enemy 9 m ahead on the same line: none on the ally, none short of the enemy. The client does the
// same with its copies (st1, stickprobe: 6 attaches on the enemy, 0 on the ally hero bot or the Friendly Bot).
func TestStickyBombsPassAnAllyAndStickToTheEnemyBehind(t *testing.T) {
	t.Parallel()
	const winston uint64 = guidname.HeroWinston
	var echo uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Echo" {
			echo = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{2, 1})) },
		sceneHero{"Alpha", echo, 0}, sceneHero{"Ally", winston, 0}, sceneHero{"Bravo", winston, 1})
	a, ally, e := s.order[0], s.order[1], s.order[2]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(ally, a, [3]float64{0, 0, 4})
	s.placeFrom(e, a, [3]float64{0, 0, 9})
	still := func(buttons int) []actor {
		return []actor{{a, steady(input{buttons: buttons})}, {ally, steady(input{})}, {e, steady(input{})}}
	}
	s.drive(0.2, still(0)...)
	s.drive(0.4, still(0x02)...)
	onEnemy := 0
	for range 8 {
		s.drive(0.1, still(0)...)
		onEnemy = 0
		for _, r := range s.a.m.combat.Rockets() {
			if r.Carrier == ally.Entity() {
				t.Fatalf("a bomb stuck to the ally 0x%X", ally.Entity())
			}
			if r.Stuck && r.Carrier == e.Entity() {
				onEnemy++
			}
		}
		if onEnemy > 0 {
			break
		}
	}
	if onEnemy == 0 {
		t.Fatalf("no bomb reached the enemy 0x%X behind the ally", e.Entity())
	}
}
