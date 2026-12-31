// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/gamehost"
)

// Catches: a pet's kill starring the victim in the Play of the Game and giving its master no personal highlight (U-0042,
// F-2529). The victim's 0x1D8 scores the killer of its 0x3E (#392), which for a pet's kill is the pet; the records named the
// turret, no player was its star, and the victim's own 0-point record won. Census: each pet the heroes make (made with the
// player's body as maker, as their graphs make them) and a pet's pet (Echo's copy's turret: the maker a made entity) score for
// the master, one play with his own kill; a pet of no player stars no one.
func TestAPetsKillScoresThePlayOfTheGameForItsMaster(t *testing.T) {
	t.Parallel()
	pets := []struct {
		name       string
		definition uint64
	}{
		{"Torbjorn's turret", guidname.EntityTorbjornTurret},
		{"Symmetra's Sentry Turret", guidname.EntitySentryTurret},
		{"Junkrat's Steel Trap", guidname.EntitySteelTrap},
		{"Junkrat's Concussion Mine", guidname.EntityConcussionMine},
		{"Junkrat's RIP-Tire", guidname.EntityRipTire},
		{"Ashe's B.O.B.", guidname.EntityBob},
		{"D.Va's mech", guidname.EntityMech},
		{"Wrecking Ball's Minefield mine", guidname.EntityMinefieldMine},
		{"Widowmaker's Venom Mine", guidname.EntityVenomMine},
		{"Tracer's Pulse Bomb", guidname.EntityPulseBomb},
		{"Echo's Sticky Bomb", guidname.EntityStickyBomb},
	}
	a, ps := deathmatchBench(t, 2, nil)
	a.run(1)
	const kill = guidname.PotgResurrection
	master := ps[1]
	for _, pet := range pets {
		id, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: pet.definition, Maker: master.body})
		if !ok {
			t.Fatalf("%s: not made", pet.name)
		}
		if e := a.m.made.Get(id); e == nil || e.Master != master.entity {
			t.Fatalf("%s: made with no master", pet.name)
		}
		if got := a.m.potgCredit(id); got != master.body {
			t.Errorf("%s: its kill scores for %08X, want its master's body %08X", pet.name, got, master.body)
		}
	}
	turret, _ := a.m.madeSet().MakeEntity(nodes.Making{Definition: guidname.EntityTorbjornTurret, Maker: master.body})
	copyPet, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: guidname.EntityTorbjornTurret, Maker: turret})
	if !ok || a.m.potgCredit(copyPet) != master.body {
		t.Errorf("a pet's pet scores for %08X, want the player's body %08X", a.m.potgCredit(copyPet), master.body)
	}
	stray, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: guidname.EntityTorbjornTurret, Maker: GameModeEntity, HasTeam: true, Team: 1})
	if !ok || a.m.potgCredit(stray) != stray {
		t.Errorf("a pet of no player scores for %08X, want itself", a.m.potgCredit(stray))
	}

	// The live case: the victim's own 0-point record and the turret's 50 in one tick, then his own kill: he is the star of one
	// play of both kills.
	a.m.takeOrder(potgOrder(ps[0].body, kill, 0))
	a.m.takeOrder(potgOrder(turret, kill, 50))
	a.run(0.5)
	a.m.takeOrder(potgOrder(master.body, kill, 50))
	a.run(3)
	if s := a.m.potg; s.star != master || s.score != 100 {
		t.Fatalf("star %v (master %v), score %g; want the turret's master with both kills, 100", s.star != nil, s.star == master, s.score)
	}
}

// Catches: Torbjorn's turret kill that scored no Play of the Game or highlight for him (U-0042, live: star the victim, score 0).
// A turret's shots are a madeGun's, which has no client: the Eliminated (0x93) of its kill went to nobody, so his 0x1D8 n0
// never scored it. The enemy 6 m ahead is taken down to 5 % at 3 s, the turret's shots kill it; its kill must make Torbjorn the star with a
// score. Fails without combat.Mastered.
func TestTorbjornsTurretKillMakesHimTheStar(t *testing.T) {
	t.Parallel()
	var s *scene
	died := false
	torbScene(t, 6, func(at *scene, _ *entities.Entity, time float64) {
		s = at
		died = died || at.a.m.combat.IsDead(at.order[1])
		if time == 3 {
			if _, err := at.a.m.HurtBots(at.order[1], gamehost.BotWhich{Team: gamehost.WhichSelf}, 0.05); err != nil {
				t.Fatalf("hurt the enemy: %v", err)
			}
		}
	})
	if !died {
		t.Fatal("the turret did not kill the enemy at 5 % within 3 s")
	}
	if p := s.a.m.potg; !p.has || p.star != s.order[0] || p.score <= 0 {
		t.Fatalf("play of the game: has %v, star Torbjorn %v, score %g; want Torbjorn with his turret's kill", p.has, p.star == s.order[0], p.score)
	}
}
