// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: a hero pick a client sends after its mission team has spawned taken by the server. The client's own screen stays
// shut then (component 74 field 6 is 0: TestAMissionsHeroSelectStaysShutOnceTheTeamHasSpawned), but a pick sent anyway reached
// the controller's graph, whose hero select (0x288B n187) asks STUConfigVarGetHeroSelectCanSelectHero and was answered 1, so
// it stored the pick and made the new body. By the data the missions' controllers allow the select only while the owner has
// no pawn (0x0D2A, 0x0F44, 0x194E n0 -> n1 hold 0x68A; 0xC90 n9 sets #8419, n6's m_allowHeroSelect). The line-up's pick before
// the first body is taken, and so is a pick while the body is dead (it comes with the respawn); the living body's is refused.
// The player's death is the test's own (combat.Kill): assisted, it proves no ordinary play.
func TestAMissionTakesAHeroPickOnlyBeforeTheFirstBodyAndWhileDead(t *testing.T) {
	t.Run("Uprising", func(t *testing.T) {
		a, ps := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 2, false) // a lone player's death loses the mission, which closes the hero select
		a.uprisingToPlay(ps)
		a.run(3)
		checkMissionPicks(t, a, ps[0])
	})
	t.Run("Storm Rising", func(t *testing.T) {
		a, ps := stormBench(t, stormStoryNormal, 1, false)
		a.stormToPlay(ps)
		a.run(3)
		checkMissionPicks(t, a, ps[0])
	})
	t.Run("Retribution", func(t *testing.T) {
		a, p := retributionBench(t, guidname.CardRetributionStoryLegendary)
		a.runToPlay()
		a.run(3)
		checkMissionPicks(t, a, p)
	})
}

// checkMissionPicks: the line-up's pick made the first body; a pick of another story hero by the living body leaves the hero,
// the body and every stored pick as they were; the same pick while the body is dead is stored for the respawn.
func checkMissionPicks(t *testing.T, a *bench, p *Player) {
	t.Helper()
	first, body := p.hero.GUID, p.body
	if !p.hasBody || first == 0 || a.m.combat.IsDead(p) {
		t.Fatalf("the line-up's pick made no living body (body %v, hero %X)", p.hasBody, first)
	}
	other := otherMissionHero(t, a, p)
	a.pick(p, other)
	a.run(2)
	if p.hero.GUID != first || p.body != body {
		t.Errorf("a pick by the living body was taken: hero %X -> %X, body %d -> %d", first, p.hero.GUID, body, p.body)
	}
	if storedPick(p) == other {
		t.Errorf("a pick by the living body was stored (%X)", other)
	}
	if !a.m.combat.Kill(p, nil) {
		t.Fatal("the player's body could not be killed")
	}
	a.run(0.5)
	if !a.m.combat.IsDead(p) {
		t.Fatal("the player's body is not dead")
	}
	a.pick(p, other)
	a.run(0.5)
	if storedPick(p) != other {
		t.Errorf("a pick while dead was not stored for the respawn: stored %X, want %X", storedPick(p), other)
	}
}

// storedPick is the hero the match holds for the player's next body: the controller graph's HeroSelectHero 0x3369 where the
// controller runs from its graph, else the hand path's pick (Player.picked); 0 for none.
func storedPick(p *Player) uint64 {
	if p.controller != nil {
		return heroSelectHero(p)
	}
	if p.picked.IsSet() {
		return p.picked.Get()
	}
	return 0
}

// otherMissionHero is a hero of the mission's roster for the player's team other than the one it plays.
func otherMissionHero(t *testing.T, a *bench, p *Player) uint64 {
	t.Helper()
	for _, hero := range a.m.missionRoster(p.team) {
		if hero != p.hero.GUID {
			return hero
		}
	}
	t.Fatal("the mission's roster has no other hero")
	return 0
}
