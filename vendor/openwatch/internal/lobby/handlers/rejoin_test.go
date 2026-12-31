// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
)

// gameLeft tells the lobby a player's game left a match, as the game server does.
func (f *fixture) gameLeft(ev gamehost.Left) {
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	handlers.GameLeft(f.h.Server, ev)
}

// offered reports whether a 53000 came among the messages, and its type and queue card.
func offered(p *player) (lobbyType, card uint64, ok bool) {
	for _, m := range p.Flush() {
		if m.CRC == jamgroups.MatchLobby && m.ID == 53000 {
			lobby := jamcodec.MessageAt(m.Value, "+0x78")
			key := jamcodec.MessageAt(lobby, "+0x0")
			return jamcodec.UintAt(lobby, "+0x60"), jamcodec.UintAt(jamcodec.MessageAt(key, "+0x0"), "+0x0"), true
		}
	}
	return 0, 0, false
}

// A competitive match's dropped game is offered Rejoin Match: the match lobby of a popped queue (53000 of type 4) on
// the match's card, which shows the main menu's REJOIN MATCH; its 52901 puts the player back into the match on its team.
// A player who left, or dropped out of a match of another kind, is offered nothing.
func TestADroppedCompetitiveGameRejoinsItsMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	ctx := context.Background()
	handoffs, err := f.h.Game.CreateMatch(ctx, gamehost.MapSpec{TeamSizes: [2]int{1, 1}},
		[]gamehost.PlayerSpec{{Account: b.account.ID, Name: "Bravo"}}, guidname.CardCompetitiveSeason32)
	if err != nil {
		t.Fatal(err)
	}
	match := handoffs[0].Match
	placed(a)
	drop := gamehost.Left{Account: a.account.ID, Match: match, Ranked: true, Card: guidname.CardCompetitiveSeason32, Team: 1, Role: 2, Dropped: true}
	for _, ev := range []gamehost.Left{
		{Account: a.account.ID, Match: gamehost.MatchID{801, 1}, Ranked: true, Card: guidname.CardCompetitiveSeason32, Team: 1},
		{Account: a.account.ID, Match: gamehost.MatchID{802, 1}, Card: guidname.CardCompetitiveSeason32, Team: 1, Dropped: true},
	} {
		f.gameLeft(ev)
		if _, _, ok := offered(a); ok {
			t.Fatalf("Rejoin Match offered after %+v", ev)
		}
	}
	leftGames := a.account.Profile.LeftGames
	f.gameLeft(drop)
	checkCompetitiveDrop(t, a.account.Profile, 0, 0)
	if got := a.account.Profile.LeftGames; got != leftGames {
		t.Fatalf("leave history after drop = %#x, want %#x", got, leftGames)
	}
	if kind, card, ok := offered(a); !ok || kind != matchmaker.GameQueue || card != guidname.CardCompetitiveSeason32 {
		t.Fatalf("offer %v of type %d on card %X, want type %d on %X", ok, kind, card, matchmaker.GameQueue, uint64(guidname.CardCompetitiveSeason32))
	}
	f.gameLeft(drop)
	if got := messagesOf(a.Flush(), jamgroups.MatchLobby, 53003); len(got) != 0 {
		t.Fatal("a repeated drop closed the rejoin offer")
	}
	a.Send(jamgroups.MatchLobbyOut, 52901, rejoinMessage(gamehost.MatchID{803, 1}))
	rejoin := rejoinMessage(match)
	a.Send(jamgroups.MatchLobbyOut, 52901, rejoin)
	a.Expect(jamgroups.Handoff, 20600)
	players, err := f.h.Game.Lineup(ctx, match)
	if err != nil {
		t.Fatal(err)
	}
	var team = -1
	for _, p := range players {
		if p.Account == a.account.ID {
			team = p.Team
		}
	}
	if team != 1 {
		t.Fatalf("Alpha is on team %d of the match after Rejoin Match, want 1 (lineup %+v)", team, players)
	}
	a.Send(jamgroups.MatchLobbyOut, 52901, rejoin)
	if got := messagesOf(a.Flush(), jamgroups.Handoff, 20600); len(got) != 0 {
		t.Fatalf("repeated requests sent another handoff: %+v", got)
	}
	f.h.Game.Connect(a.account.ID)
	ev := (<-f.h.Game.Events()).(gamehost.Joined)
	s := f.h.Server
	s.LockState()
	handlers.GameJoined(s, ev)
	handlers.GameResult(s, gamehost.Result{Account: a.account.ID, Match: match, Ranked: true, Card: drop.Card, Outcome: 1, Played: 300}, s.Now())
	handlers.GameFinished(s, gamehost.Finished{Match: match, RejoinsClosed: true})
	s.UnlockState()
	drop.Dropped = false
	f.gameLeft(drop)
	checkCompetitiveDrop(t, a.account.Profile, 0, 0)
	if got := a.account.Profile.LeftGames; got != leftGames<<1 {
		t.Fatalf("leave history after rejoin and completion = %#x, want %#x", got, leftGames<<1)
	}
}

func TestARejoinHandoffThatDoesNotConnectCanBeRetried(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, drop := pendingCompetitiveDrop(f)
	a.Expect(jamgroups.MatchLobby, 53000)
	req := rejoinMessage(drop.Match)
	a.Send(jamgroups.MatchLobbyOut, 52901, req)
	handoff := a.Expect(jamgroups.Handoff, 20600)
	conn := jamcodec.UintAt(jamcodec.MessageAt(handoff.Value, "+0x80"), "+0x28")
	if err := f.h.Game.ReleaseHandoff(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	f.gameLeft((<-f.h.Game.Events()).(gamehost.Left))
	a.Expect(jamgroups.MatchLobby, 53000)
	checkCompetitiveDrop(t, a.account.Profile, 0, 0)
	a.Send(jamgroups.MatchLobbyOut, 52901, req)
	a.Expect(jamgroups.Handoff, 20600)
	s := f.h.Server
	s.LockState()
	handlers.GameFinished(s, gamehost.Finished{Match: drop.Match, RejoinsClosed: true})
	now := s.Now()
	s.UnlockState()
	a.Expect(jamgroups.MatchLobby, 53003)
	checkCompetitiveDrop(t, a.account.Profile, 1, now.Add(15*time.Minute).Unix())
}

func TestASecondDropAfterRejoinGetsItsOwnOffer(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, drop := pendingCompetitiveDrop(f)
	a.Expect(jamgroups.MatchLobby, 53000)
	req := rejoinMessage(drop.Match)
	a.Send(jamgroups.MatchLobbyOut, 52901, req)
	a.Expect(jamgroups.Handoff, 20600)
	s := f.h.Server
	f.h.Game.Connect(a.account.ID)
	joined := (<-f.h.Game.Events()).(gamehost.Joined)
	s.LockState()
	handlers.GameJoined(s, joined)
	s.UnlockState()
	a.Expect(jamgroups.MatchLobby, 53000)

	f.h.Game.Disconnect(a.account.ID)
	second := (<-f.h.Game.Events()).(gamehost.Left)
	second.Dropped = true
	f.gameLeft(second)
	checkCompetitiveDrop(t, a.account.Profile, 0, 0)
	if _, _, ok := offered(a); !ok {
		t.Fatal("the second drop did not offer rejoin")
	}
	s.LockState()
	handlers.GameFinished(s, gamehost.Finished{Match: drop.Match, RejoinsClosed: true})
	now := s.Now()
	s.UnlockState()
	checkCompetitiveDrop(t, a.account.Profile, 1, now.Add(15*time.Minute).Unix())
}

func TestForfeitingACompetitiveRejoinClosesIt(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, drop := pendingCompetitiveDrop(f)
	a.Expect(jamgroups.MatchLobby, 53000)
	a.Send(jamgroups.MatchLobbyOut, 52902, rejoinMessage(drop.Match))
	a.Expect(jamgroups.Ranked, 36300)
	s := f.h.Server
	s.LockState()
	handlers.GameFinished(s, gamehost.Finished{Match: drop.Match, RejoinsClosed: true})
	now := s.Now()
	s.UnlockState()
	checkCompetitiveDrop(t, a.account.Profile, 1, now.Add(15*time.Minute).Unix())
	a.Send(jamgroups.MatchLobbyOut, 52901, rejoinMessage(drop.Match))
	a.Expect(jamgroups.MatchLobby, 53003)
}

func rejoinMessage(match gamehost.MatchID) jamcodec.Message {
	return jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{uint64(match[0]), uint64(match[1])}}}
}

func pendingCompetitiveDrop(f *fixture) (*player, gamehost.Left) {
	f.t.Helper()
	a, b := f.login("Alpha"), f.login("Bravo")
	placed(a)
	card := f.h.Server.Content.Ranked.Current().Card
	handoffs, err := f.h.Game.CreateMatch(context.Background(), gamehost.MapSpec{TeamSizes: [2]int{1, 1}},
		[]gamehost.PlayerSpec{{Account: b.account.ID, Name: "Bravo"}}, card)
	if err != nil {
		f.t.Fatal(err)
	}
	drop := gamehost.Left{Account: a.account.ID, Match: handoffs[0].Match, Ranked: true, Card: card, Team: 1, Role: 2, Dropped: true}
	f.gameLeft(drop)
	return a, drop
}

func TestAnExpiredCompetitiveDropPenalizesAnOfflinePlayerOnce(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	account, err := f.h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	account.Profile.Ratings["tank"], account.Profile.Matches["tank"] = content.DefaultRating, 10
	if err := account.Save(); err != nil {
		t.Fatal(err)
	}
	s := f.h.Server
	match := gamehost.MatchID{808, 1}
	drop := gamehost.Left{Account: account.ID, Match: match, Ranked: true, Card: s.Content.Ranked.Current().Card, Team: 1, Role: 2, Dropped: true}
	saved := func() *accounts.Profile {
		t.Helper()
		p, err := accounts.LoadOrCreate(account.Path, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	f.gameLeft(drop)
	checkCompetitiveDrop(t, saved(), 0, 0)
	s.LockState()
	handlers.GameFinished(s, gamehost.Finished{Match: match, RejoinsClosed: true})
	now := s.Now()
	s.UnlockState()
	checkCompetitiveDrop(t, saved(), 1, now.Add(15*time.Minute).Unix())
	f.gameLeft(drop)
	s.LockState()
	handlers.GameFinished(s, gamehost.Finished{Match: match, RejoinsClosed: true})
	s.UnlockState()
	checkCompetitiveDrop(t, saved(), 1, now.Add(15*time.Minute).Unix())
	if got := saved().LeftGames; got != 1 {
		t.Fatalf("leave history = %#x, want one leave", got)
	}
}

func checkCompetitiveDrop(t *testing.T, p *accounts.Profile, leaves int, suspended int64) {
	t.Helper()
	if rating, matches := content.RatingOf(p, "tank"), content.MatchesOf(p, "tank"); p.CompLeaves != leaves ||
		p.CompSuspended != suspended || rating != content.DefaultRating-50*leaves || matches != 10+leaves {
		t.Fatalf("competitive leaves = %d, suspended until %d, rating = %d, matches = %d; want %d leaves, suspended until %d",
			p.CompLeaves, p.CompSuspended, rating, matches, leaves, suspended)
	}
}
