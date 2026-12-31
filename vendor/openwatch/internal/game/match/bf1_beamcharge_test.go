// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// symBeamGraph is Symmetra's beam: n48 (s25) raises the level #59 through #2004 while the beam's target #536 passes its filter:
// heroes (kind 64), none of 128, one of two tags, and Team(candidate) != Team(self).
const symBeamGraph = 0x157C

// bf1SymLevel holds Symmetra's beam on a hero of the team 6 m ahead for 5 s and answers the level #59 her beam reached and
// whether her target #536 named him while it was held.
func bf1SymLevel(t *testing.T, team int) (level float64, aimed bool) {
	t.Helper()
	a := newBenchWith(t, practice([2]int{2, 1}), func(d *Deps) {
		d.Bots = &bots.Table{}
		d.Collision = beamFloor(t)
	})
	sym := a.join(1, "Symmetra", 0)
	other := a.join(2, "Other", team)
	a.spawn(sym)
	a.spawn(other)
	a.pick(sym, Symmetra)
	a.pick(other, guidname.HeroReaper)
	a.run(1)
	outOfSpawnRoom(sym)
	here := sym.mover.Position
	other.mover.Relocate([3]float64{here[0], here[1], here[2] + 6})
	a.run(0.2)
	for i := 0; i < 10; i++ {
		symStep(a, sym, 0, other, 0, 0)
	}
	for i := 0; i < 312; i++ {
		symStep(a, sym, 0x01, other, 0, 0)
		a.m.combat.VitalsOf(other).Heal(10000) // an enemy stays alive and on the beam
		if expr.ToEntity(symVar(sym.bodyScript.Comp, symBeamGraph, 536)) == other.Body() {
			aimed = true
		}
		if v := exprFloat(symVar(sym.bodyScript.Comp, symBeamGraph, 59)); v > level {
			level = v
		}
	}
	return level, aimed
}

// Catches: Symmetra's beam charging on an ally. The level rises on an enemy and stays at 0 on an ally, whom the ray goes through.
func TestSymmetrasBeamChargesOnAnEnemyAndNotOnAnAlly(t *testing.T) {
	t.Parallel()
	enemy, aimedEnemy := bf1SymLevel(t, 1)
	ally, aimedAlly := bf1SymLevel(t, 0)
	t.Logf("ROW level on the enemy %.0f (aimed %v), on the ally %.0f (aimed %v)", enemy, aimedEnemy, ally, aimedAlly)
	if !aimedEnemy {
		t.Fatal("the beam did not name the enemy")
	}
	if aimedAlly {
		t.Error("the beam named the ally")
	}
	if enemy < 1 {
		t.Errorf("control: the level on an enemy reached %.0f", enemy)
	}
	if ally > 0 {
		t.Errorf("the level on an ally reached %.0f", ally)
	}
}

// Catches: an ally on the line stopping a beam (the rays go through the caster's side): the enemy behind him is hurt and the ally not.
func TestABeamGoesThroughAnAllyToTheEnemyBehindHim(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Zarya", "Echo"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			buttons := btnPrimary
			if hero == "Echo" {
				buttons = echoBeam
			}
			s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{2, 1})) },
				sceneHero{"Beam", heroNamed(t, hero), 0}, sceneHero{"Ally", tankHero, 0}, sceneHero{"Foe", tankHero, 1})
			a, ally, foe := s.order[0], s.order[1], s.order[2]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(ally, a, [3]float64{0, 0, 4})
			s.placeFrom(foe, a, [3]float64{0, 0, 8})
			idle := actor{ally, steady(input{})}
			still := actor{foe, steady(input{})}
			s.drive(0.3, actor{a, steady(input{held: true})}, idle, still)
			allyBefore, foeBefore := healthOf(s, ally), healthOf(s, foe)
			s.drive(2, actor{a, steady(input{buttons: buttons, held: true})}, idle, still)
			lostAlly, lostFoe := allyBefore-healthOf(s, ally), foeBefore-healthOf(s, foe)
			t.Logf("ROW %s through an ally: ally lost %.1f, foe lost %.1f", hero, lostAlly, lostFoe)
			if lostAlly > 0 {
				t.Errorf("the ally lost %.1f", lostAlly)
			}
			if lostFoe <= 0 {
				t.Errorf("the foe behind him lost %.1f", lostFoe)
			}
		})
	}
}

// Catches: Zarya's energy rising from her beam on an ally. Her energy comes from her barriers, so a beam on either side leaves it flat.
func TestZaryasEnergyStaysFlatUnderHerBeam(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name string
		team int
	}{{"enemy", 1}, {"ally", 0}} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			a := newBenchWith(t, practice([2]int{2, 1}), func(d *Deps) {
				d.Bots = &bots.Table{}
				d.Collision = beamFloor(t)
			})
			z := a.join(1, "Zarya", 0)
			other := a.join(2, "Other", row.team)
			a.spawn(z)
			a.spawn(other)
			a.pick(z, heroNamed(t, "Zarya"))
			a.pick(other, guidname.HeroReaper)
			a.run(1)
			outOfSpawnRoom(z)
			here := z.mover.Position
			other.mover.Relocate([3]float64{here[0], here[1], here[2] + 6})
			a.run(0.2)
			var most float64
			for i := 0; i < 187; i++ {
				symStep(a, z, 0x01, other, 0, 0)
				a.m.combat.VitalsOf(other).Heal(10000)
				most = max(most, zaryaEnergy(z))
			}
			t.Logf("ROW Zarya's energy under her beam on the %s: %.1f", row.name, most)
			if most > 0 {
				t.Errorf("her energy reached %.1f", most)
			}
		})
	}
}
