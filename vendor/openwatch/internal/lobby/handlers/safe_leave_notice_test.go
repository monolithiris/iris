// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
)

const safeLeaveDelay = 150 * time.Millisecond

type safeLeaveNotice struct {
	departed uint64
	sent     []uint64
	at       time.Time
}

type safeLeaveHost struct {
	gamehost.GameHost
	notices chan safeLeaveNotice
}

func (h safeLeaveHost) NotifySafeLeave(ctx context.Context, match gamehost.MatchID, departed uint64, team int, recipients []uint64) ([]uint64, error) {
	sent, err := h.GameHost.NotifySafeLeave(ctx, match, departed, team, recipients)
	if len(sent) > 0 {
		h.notices <- safeLeaveNotice{departed, sent, time.Now()}
	}
	return sent, err
}

func rankedNoticeFixture(t *testing.T) (*fixture, []*player, gamehost.MatchID, <-chan safeLeaveNotice) {
	t.Helper()
	f := newFixture(t, matchmaker.Settings{})
	players := []*player{f.login("Alpha"), f.login("Bravo"), f.login("Charlie"), f.login("Delta")}
	placed(players...)
	s := f.h.Server
	notices := make(chan safeLeaveNotice, 8)
	base := time.Now()
	s.LockState()
	defer s.UnlockState()
	s.Clock = func() time.Time { return time.Unix(lobbytest.Now, 0).Add(time.Since(base)) }
	s.Settings.LeaveRules.SafeLeave = safeLeaveDelay
	s.Game = safeLeaveHost{GameHost: f.h.Game, notices: notices}
	var specs []gamehost.PlayerSpec
	for i, p := range players {
		team := 0
		if i == 3 {
			team = 1
		}
		specs = append(specs, gamehost.PlayerSpec{Account: p.account.ID, Name: p.account.Name, Team: team,
			Rank: &gamehost.Rank{Rating: content.DefaultRating}})
	}
	handoffs, err := f.h.Game.CreateMatch(t.Context(), gamehost.MapSpec{TeamSizes: [2]int{3, 3}}, specs, s.Content.Ranked.Current().Card)
	if err != nil {
		t.Fatal(err)
	}
	match := handoffs[0].Match
	for _, spec := range specs {
		f.h.Game.Connect(spec.Account)
		s.Social.SetMatchTeam(matchKey(match), spec.Account, spec.Team)
	}
	return f, players, match, notices
}

func expectSafeLeaveNotice(t *testing.T, notices <-chan safeLeaveNotice, departed uint64, at time.Time, want ...uint64) {
	t.Helper()
	select {
	case notice := <-notices:
		if notice.departed != departed || !slices.Equal(slices.Sorted(slices.Values(notice.sent)), slices.Sorted(slices.Values(want))) {
			t.Fatalf("notice %+v, want %d leaving and %v recipients", notice, departed, want)
		}
		if notice.at.Sub(at) < safeLeaveDelay {
			t.Fatalf("notice sent after %v, want at least %v", notice.at.Sub(at), safeLeaveDelay)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the safe-leave notice did not arrive")
	}
}

func expectNoSafeLeaveNotice(t *testing.T, notices <-chan safeLeaveNotice) {
	t.Helper()
	select {
	case notice := <-notices:
		t.Fatalf("unexpected safe-leave notice %+v", notice)
	case <-time.After(2 * safeLeaveDelay):
	}
}

func TestCompetitiveSafeLeaveNotifiesOnlyTeammatesOnceTheTimerPasses(t *testing.T) {
	t.Parallel()
	f, players, match, notices := rankedNoticeFixture(t)
	a, b, c := players[0], players[1], players[2]
	at := time.Now()
	f.h.Game.Disconnect(a.account.ID)
	s := f.h.Server
	s.LockState()
	handlers.GameResult(s, gamehost.Result{Account: a.account.ID, Match: match, Card: s.Content.Ranked.Current().Card,
		Ranked: true, Left: true, Outcome: int(accounts.Loss), Played: 120}, s.Now())
	s.UnlockState()
	leftRanked(f, a, match, true, false)
	expectSafeLeaveNotice(t, notices, a.account.ID, at, b.account.ID, c.account.ID)

	f.h.Game.Disconnect(c.account.ID)
	leftRanked(f, c, match, true, false)
	expectNoSafeLeaveNotice(t, notices)
}

// A player who leaves after the last enemy left gets no leave (gamehost.Left.Cancelled), and an enemy can still come back to the match.
// Catches: its teammates, a player short then, not told that they may leave, or given a leave when they do.
func TestALeaveFromAnEmptyEnemyTeamStillLetsTheTeammatesLeave(t *testing.T) {
	t.Parallel()
	f, players, match, notices := rankedNoticeFixture(t)
	a, b, c := players[0], players[1], players[2]
	at := time.Now()
	f.h.Game.Disconnect(a.account.ID)
	s := f.h.Server
	s.LockState()
	s.RankedLeaves[a.account.ID] = lobby.RankedLeave{Match: match, Asked: true}
	handlers.GameLeft(s, gamehost.Left{Account: a.account.ID, Name: a.account.Name, Match: match, Ranked: true, Cancelled: true,
		Card: s.Content.Ranked.Current().Card, Role: 2})
	s.UnlockState()
	expectSafeLeaveNotice(t, notices, a.account.ID, at, b.account.ID, c.account.ID)

	f.h.Game.Disconnect(b.account.ID)
	leftRanked(f, b, match, true, false)
	for _, p := range []*player{a, b} {
		if n := p.account.Profile.CompLeaves; n != 0 {
			t.Errorf("%s has %d leaves, want none", p.account.Name, n)
		}
	}
}

func reenterRankedNoticeMatch(t *testing.T, f *fixture, p *player, match gamehost.MatchID) {
	t.Helper()
	spec := gamehost.PlayerSpec{Account: p.account.ID, Name: p.account.Name, Team: 0,
		Rank: &gamehost.Rank{Rating: content.DefaultRating}}
	if _, err := f.h.Game.JoinMatch(t.Context(), match, []gamehost.PlayerSpec{spec}); err != nil {
		t.Fatal(err)
	}
	f.h.Game.Connect(p.account.ID)
	s := f.h.Server
	s.LockState()
	handlers.GameJoined(s, gamehost.Joined{Account: p.account.ID, Match: match, Team: 0, Ranked: true, Card: s.Content.Ranked.Current().Card})
	s.UnlockState()
}

func TestCompetitiveSafeLeaveDoesNotAnnounceAfterAQuickRejoin(t *testing.T) {
	t.Parallel()
	f, players, match, notices := rankedNoticeFixture(t)
	a := players[0]
	f.h.Game.Disconnect(a.account.ID)
	leftRanked(f, a, match, false, true)
	reenterRankedNoticeMatch(t, f, a, match)
	expectNoSafeLeaveNotice(t, notices)
}

func TestCompetitiveSafeLeaveDoesNotAnnounceAfterTheMatchEnds(t *testing.T) {
	t.Parallel()
	f, players, match, notices := rankedNoticeFixture(t)
	a := players[0]
	f.h.Game.Disconnect(a.account.ID)
	leftRanked(f, a, match, false, true)
	for _, p := range players[1:] {
		f.h.Game.Disconnect(p.account.ID)
	}
	s := f.h.Server
	s.LockState()
	handlers.GameFinished(s, gamehost.Finished{Match: match, RejoinsClosed: true})
	s.UnlockState()
	expectNoSafeLeaveNotice(t, notices)
}

// Catches: a suspension for a player whose game was out when a teammate left for good, and who leaves a minute later (#789).
func TestCompetitiveSafeLeaveCoversATeammateWhoWasOutAtTheLeave(t *testing.T) {
	t.Parallel()
	f, players, match, _ := rankedNoticeFixture(t)
	a, b := players[0], players[1]
	f.h.Game.Disconnect(a.account.ID)
	leftRanked(f, a, match, false, true)
	f.h.Game.Disconnect(b.account.ID)
	leftRanked(f, b, match, true, false)
	time.Sleep(2 * safeLeaveDelay) // back after the notice, which gives the time to those in the match
	reenterRankedNoticeMatch(t, f, a, match)
	f.h.Game.Disconnect(a.account.ID)
	leftRanked(f, a, match, true, false)
	p := a.account.Profile
	if p.CompLeaves != 0 || content.RatingOf(p, "tank") != content.DefaultRating-50 {
		t.Fatalf("Alpha took %d leaves and %d rating, want no leave and the loss", p.CompLeaves, content.RatingOf(p, "tank"))
	}
	if b.account.Profile.CompLeaves != 1 {
		t.Fatalf("Bravo took %d leaves, want 1", b.account.Profile.CompLeaves)
	}
}

func TestCompetitiveSafeLeaveStillAppliesAfterARejoinIfAlreadyAnnounced(t *testing.T) {
	t.Parallel()
	f, players, match, notices := rankedNoticeFixture(t)
	a, b, c := players[0], players[1], players[2]
	at := time.Now()
	f.h.Game.Disconnect(a.account.ID)
	leftRanked(f, a, match, false, true)
	expectSafeLeaveNotice(t, notices, a.account.ID, at, b.account.ID, c.account.ID)
	reenterRankedNoticeMatch(t, f, a, match)

	f.h.Game.Disconnect(b.account.ID)
	leftRanked(f, b, match, true, false)
	p := b.account.Profile
	if p.CompLeaves != 0 || content.RatingOf(p, "tank") != content.DefaultRating-50 {
		t.Fatalf("Bravo took %d leaves and %d rating, want no penalty and the ordinary loss", p.CompLeaves, content.RatingOf(p, "tank"))
	}
}
