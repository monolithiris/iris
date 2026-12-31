// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: Play vs AI players who always defended. The Play vs AI cards give the AI team 1, the attack modes' graph names team 1
// the attacker (0xF4A n103) and plays one round, so the players never attacked; and a player's side asked for the AI's team
// moved him onto it (changeTeam had no AI check). Over a few match seeds the players' team attacks in some matches and defends
// in the others, both side variables agree, and a player who asks for the other side stays on the players' team.
func TestPlayVsAIPlayersAttackInSomeMatchesAndNeverJoinTheAI(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{2, 2})
	if !ok {
		t.Skip("no Gibraltar Escort")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 1}}, true
	attacks := map[int]int{}
	for seed := uint64(1); seed <= 6; seed++ {
		a := newBenchWith(t, game, serverOnly(nil))
		a.m.seed = seed
		p := a.join(1, "blue", 0)
		a.spawn(p)
		a.pick(p, strikeHero)
		untilControl(t, a, p)
		attack, ok := a.m.sideTeam(gamehost.SideAttack)
		defend, _ := a.m.sideTeam(gamehost.SideDefend)
		if !ok || defend != 1-attack {
			t.Fatalf("seed %d: attacking team %d (%v), defending %d, want one of each", seed, attack, ok, defend)
		}
		attacks[attack]++
		other := gamehost.SideAttack
		if attack == p.team {
			other = gamehost.SideDefend
		}
		if _, err := a.m.ChooseSide(p, other); !errors.Is(err, gamehost.ErrTeamFull) || p.team != 0 {
			t.Errorf("seed %d: asking for %s (the AI's side) gave %v and team %d, want refused and team 0", seed, other, err, p.team)
		}
	}
	if attacks[0] == 0 || attacks[1] == 0 {
		t.Errorf("attacking teams over the seeds %v, want the players' team 0 and the AI's team 1 each in some matches", attacks)
	}
}
