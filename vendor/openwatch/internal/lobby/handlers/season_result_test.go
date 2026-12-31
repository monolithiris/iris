// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/skill"
)

func TestLateCompetitiveResultKeepsItsCareerSeasonAndCurrentRating(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	s := f.h.Server
	ranked := s.Content.Ranked
	s.LockState()
	if err := ranked.SetSeason(31); err != nil {
		s.UnlockState()
		t.Fatal(err)
	}
	old := ranked.Current()
	s.UnlockState()
	a, b := f.login("Alpha"), f.login("Bravo")
	match := queueApart(f, old.OpenCard, a, b)
	a.Flush()
	b.Flush()

	const startPoints, currentRating, currentWins, currentMatches = 100, 3476, 12, 27
	mmr := skill.Rating{Mu: 3550, Sigma: skill.SettledSigma, Games: 43}
	won := gamehost.Result{Account: a.account.ID, Match: match, Outcome: int(accounts.Win), Played: 600, NoXP: true,
		Ranked: true, Card: old.OpenCard, Heroes: []gamehost.HeroResult{
			{Hero: guidname.HeroAna, Totals: map[uint64]float64{
				guidname.StatGamesPlayed: 1, guidname.StatMatchesWon: 1, guidname.StatTimePlayed: 600,
			}},
		}}
	s.LockState()
	if err := ranked.SetSeason(32); err != nil {
		s.UnlockState()
		t.Fatal(err)
	}
	p := a.account.Profile
	p.RatedSeason = old.Number
	ranked.Roll(p)
	p.CompPoints = startPoints
	p.Ratings["open"], p.Wins["open"], p.Matches["open"] = currentRating, currentWins, currentMatches
	p.Skill = map[string]skill.Rating{"open": mmr}
	handlers.GameResult(s, won, s.Now())
	handlers.GameResult(s, won, s.Now())
	s.UnlockState()

	saved, err := accounts.LoadOrCreate(a.account.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if saved.RatedSeason != 32 || saved.Ratings["open"] != currentRating || saved.Wins["open"] != currentWins ||
		saved.Matches["open"] != currentMatches || saved.Skill["open"] != mmr {
		t.Errorf("the late result changed season 32: season %d, ratings %v, wins %v, matches %v, skill %v",
			saved.RatedSeason, saved.Ratings, saved.Wins, saved.Matches, saved.Skill)
	}
	if saved.CompPoints != 115 {
		t.Errorf("competitive points = %d, want the prior balance plus one win", saved.CompPoints)
	}
	var oldWins, newWins float64
	saved.EachCareer(func(category, hero, stat uint64, value float64) {
		if hero != guidname.HeroAna || stat != guidname.StatMatchesWon {
			return
		}
		switch category >> 16 {
		case 31:
			oldWins += value
		case 32:
			newWins += value
		}
	})
	if oldWins != 1 || newWins != 0 {
		t.Errorf("career wins in season 31 = %g, in season 32 = %g, want one in 31 only", oldWins, newWins)
	}
	messages := a.Flush()
	if len(messagesOf(messages, jamgroups.Ranked, 36301)) != 0 {
		t.Error("sent a current-season rating change for the past-season match")
	}
	points := messagesOf(messages, jamgroups.ProgressionIn, 24308)
	if len(points) != 1 || jamcodec.IntAt(points[0], "+0x78") != 115 {
		t.Errorf("competitive point updates = %v, want the new balance once", points)
	}
}

func TestLeavingAPastSeasonMatchDoesNotAdvanceTheNewSeasonLadder(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	s := f.h.Server
	a := f.login("Alpha")
	ranked := s.Content.Ranked
	match := gamehost.MatchID{31, 32}
	s.LockState()
	p := a.account.Profile
	p.RatedSeason, p.CompSeason, p.CompLeaves, p.CompCompleted = ranked.Current().Number, ranked.Current().Number, 1, 4
	s.RankedLeaves[a.account.ID] = lobby.RankedLeave{Match: match, Asked: true}
	handlers.GameLeft(s, gamehost.Left{Account: a.account.ID, Match: match, Name: a.account.Name,
		Ranked: true, Card: ranked.Seasons[31].OpenCard})
	s.UnlockState()
	p, err := accounts.LoadOrCreate(a.account.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.CompSeason != 32 || p.CompLeaves != 1 || p.CompCompleted != 4 || p.CompSuspended != 0 {
		t.Errorf("past-season leave changed the season ladder: season %d, leaves %d, complete %d, suspended until %d",
			p.CompSeason, p.CompLeaves, p.CompCompleted, p.CompSuspended)
	}
	if p.LeftGames != 1 {
		t.Errorf("account-wide leave history = %d, want the one leave", p.LeftGames)
	}
}
