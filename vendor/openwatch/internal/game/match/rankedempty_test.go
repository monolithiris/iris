// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

func emptyTeamScene(t *testing.T) (*scene, *Player) {
	t.Helper()
	s := newSceneTuned(t, [2]int{2, 1}, nil, sceneHero{"A", guidname.HeroSoldier76, 0}, sceneHero{"B", guidname.HeroSoldier76, 0}, sceneHero{"C", guidname.HeroSoldier76, 1})
	s.a.m.card = 1 // a queue match, which has results
	for _, p := range s.order {
		p.rank = &gamehost.Rank{}
	}
	s.a.m.maps.ModeGUID = guidname.ModeEscort
	s.a.run(1)
	return s, s.order[2]
}

// Catches: a match that goes on against nobody after the last player of a team left (#679).
func TestARankedTeamEveryPlayerLeftLosesTheMatch(t *testing.T) {
	t.Parallel()
	s, c := emptyTeamScene(t)
	m := s.a.m
	m.Leave(c, "left")
	s.a.run(emptyTeamWait - 1)
	if m.over() {
		t.Fatal("the match ended before the wait was over")
	}
	s.a.run(2)
	if team, named := m.wonBy(); !m.over() || !named || team != 0 {
		t.Fatalf("over %v, winner %d (named %v), want a win of the team that stayed", m.over(), team, named)
	}
	if !m.Finished() {
		t.Fatal("the players are not sent home")
	}
	won, lost := 0, 0
	for _, r := range m.Results() {
		if r.Outcome == int(accounts.Win) && !r.Left {
			won++
		}
		if r.Account == c.account && r.Left {
			lost++
		}
	}
	if won != 2 || lost != 1 {
		t.Fatalf("%d wins and %d leavers in the results, want 2 and 1", won, lost)
	}
}

// Catches: a player booted for inactivity from a ranked match filed as a leaver at the boot, so that one who rejoined and won got no
// result and a suspension (#787); a boot that never comes back, or one from an unranked match, not filed as a leaver.
func TestABootedPlayerWhoRejoinsGetsTheMatchsResult(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]struct {
		rejoins, unranked bool
		outcome           accounts.Outcome
	}{
		"rejoins":      {rejoins: true, outcome: accounts.Win},
		"stays away":   {outcome: accounts.Loss},
		"not a ranked": {unranked: true, outcome: accounts.Loss},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _ := emptyTeamScene(t)
			m, a := s.a.m, s.order[0]
			if want.unranked {
				for _, p := range s.order {
					p.rank = nil
				}
			}
			m.bootPlayer(a, "booted for inactivity")
			if filed := len(m.results); !a.gone || (filed != 0) != want.unranked {
				t.Fatalf("gone %v, %d results at the boot", a.gone, filed)
			}
			if want.rejoins {
				m.Connected(s.a.joinWithSpec(gamehost.PlayerSpec{Account: a.account, Name: a.name, Team: a.team, Rank: &gamehost.Rank{}}))
			}
			s.a.run(2)
			modeEnder{m}.GameOver(0)
			var got []gamehost.Result
			for _, r := range m.Results() {
				if r.Account == a.account {
					got = append(got, r)
				}
			}
			if len(got) != 1 || got[0].Outcome != int(want.outcome) || got[0].Left == want.rejoins {
				t.Fatalf("results %+v, want one with outcome %d, a leaver's: %v", got, want.outcome, !want.rejoins)
			}
		})
	}
}

// Catches: a loss for a player who leaves, or drops, while the whole other team is gone (#788); one spared who leaves while the other
// team still plays, or after a player of it came back.
func TestLeavingAnEmptyEnemyTeamIsNoLeave(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ gone, back, drops, spared bool }{
		"the enemies are gone":           {gone: true, spared: true},
		"the enemies are gone, a drop":   {gone: true, drops: true, spared: true},
		"the enemies are gone, one back": {gone: true, back: true},
		"the enemies play":               {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, enemy := emptyTeamScene(t)
			m, a := s.a.m, s.order[0]
			if c.gone {
				m.Disconnected(enemy)
				m.Leave(enemy, "left")
				s.a.run(1)
			}
			if c.back {
				m.Connected(s.a.joinWithSpec(gamehost.PlayerSpec{Account: enemy.account, Name: enemy.name, Team: enemy.team, Rank: &gamehost.Rank{}}))
				s.a.run(1)
			}
			if c.drops {
				m.Disconnected(a)
			}
			m.Leave(a, "left")
			modeEnder{m}.GameOver(0)
			lost := false
			for _, r := range m.Results() {
				lost = lost || r.Account == a.account
			}
			if a.Spared() != c.spared || lost == c.spared {
				t.Fatalf("spared %v, a result %v, want spared %v", a.Spared(), lost, c.spared)
			}
		})
	}
}

// Catches: a wait that a rejoin does not end, and the rule applied to a custom game, to a team that still has a player and to a
// team nobody ever joined.
func TestARankedMatchGoesOnWithoutAnEmptyTeamToEndIt(t *testing.T) {
	t.Parallel()
	for name, play := range map[string]func(s *scene, c *Player){
		"rejoined": func(s *scene, c *Player) {
			s.a.m.Disconnected(c)
			s.a.m.Leave(c, "left")
			s.a.run(emptyTeamWait - 2)
			s.a.joinWithSpec(gamehost.PlayerSpec{Account: c.account, Name: c.name, Team: c.team})
		},
		"one of two left": func(s *scene, _ *Player) { s.a.m.Leave(s.order[0], "left") },
		"custom game": func(s *scene, c *Player) {
			s.a.m.custom.On = true
			s.a.m.Leave(c, "left")
		},
		"nobody joined": func(s *scene, c *Player) {
			s.a.m.Leave(c, "left")
			c.team = gamehost.SpectatorTeam
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, c := emptyTeamScene(t)
			play(s, c)
			s.a.run(emptyTeamWait + 2)
			if s.a.m.over() {
				t.Fatal("the match ended")
			}
		})
	}
}
