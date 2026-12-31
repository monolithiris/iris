// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// leftRanked is the game server's Left of a player from a competitive match of the server's season, in the tank role;
// asked says the player asked to leave it.
func leftRanked(f *fixture, p *player, match gamehost.MatchID, asked, dropped bool) {
	f.t.Helper()
	s := f.h.Server
	s.LockState()
	defer s.UnlockState()
	if asked { // as its Leave notes it, keeping what a teammate's leave noted
		l := s.RankedLeaves[p.account.ID]
		if l.Match != match {
			l = lobby.RankedLeave{Match: match}
		}
		l.Asked = true
		s.RankedLeaves[p.account.ID] = l
	}
	handlers.GameLeft(s, gamehost.Left{Account: p.account.ID, Name: p.account.Name, Match: match, Ranked: true,
		Card: s.Content.Ranked.Current().Card, Role: 2, Dropped: dropped})
}

// A competitive match left early is a loss (one match more, 50 rating less) and the season's next step of the ladder,
// whether the player asked to leave or its game dropped and never rejoined. The client is sent the cards with the suspension. A
// match the server took the player out of is no leave, and one played to its result counts towards forgiving one.
func TestLeavingACompetitiveMatchEarlyIsALeave(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	p := a.account.Profile
	p.Ratings["tank"], p.Matches["tank"] = content.DefaultRating, 10 // placed: a leave costs rating
	now := f.h.Server.Now()
	a.Collect(200 * time.Millisecond)

	leftRanked(f, a, gamehost.MatchID{901, 1}, true, false)
	if p.CompLeaves != 1 || p.CompSuspended != now.Add(15*time.Minute).Unix() ||
		content.RatingOf(p, "tank") != content.DefaultRating-50 || content.MatchesOf(p, "tank") != 11 {
		t.Fatalf("after the first leave: leaves %d, suspended until %d, tank rating %d, matches %d", p.CompLeaves,
			p.CompSuspended, content.RatingOf(p, "tank"), content.MatchesOf(p, "tank"))
	}
	state := a.Expect(jamgroups.Ranked, 36300).Value
	card := jamcodec.ListAt(jamcodec.MessageAt(state, "+0x80"), "+0x0")[0].(jamcodec.Message)
	if left, _ := card["+0x20"].(float64); left != 900 {
		t.Fatalf("the card shows %v seconds left, want 900", card["+0x20"])
	}

	leftRanked(f, a, gamehost.MatchID{902, 1}, false, false) // match.end: the server took it out
	match := gamehost.MatchID{903, 1}
	leftRanked(f, a, match, false, true)
	s := f.h.Server
	s.LockState()
	handlers.GameFinished(s, gamehost.Finished{Match: match, RejoinsClosed: true})
	s.UnlockState()
	if p.CompLeaves != 2 || p.CompSuspended != now.Add(time.Hour).Unix() {
		t.Fatalf("after a match the server ended and a drop: leaves %d, suspended until %d", p.CompLeaves, p.CompSuspended)
	}

	s.LockState()
	handlers.GameResult(s, gamehost.Result{Account: a.account.ID, Match: gamehost.MatchID{904, 1}, Outcome: int(accounts.Win),
		Played: 600, Ranked: true, Card: s.Content.Ranked.Current().Card}, s.Now())
	s.UnlockState()
	leftRanked(f, a, gamehost.MatchID{904, 1}, false, false)
	if p.CompLeaves != 2 || p.CompCompleted != 1 {
		t.Fatalf("after a match played to its result: leaves %d, completed %d", p.CompLeaves, p.CompCompleted)
	}
}

// Once a teammate left a competitive match, the rest of its team may leave it SafeLeave later with the loss alone: one who
// leaves sooner takes the leave.
func TestATeammatesLeaveMakesTheMatchSafeToLeave(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	placed(a, b, c)
	match := gamehost.MatchID{905, 1}
	s := f.h.Server
	clock := s.Now()
	s.LockState()
	s.Clock = func() time.Time { return clock }
	for _, p := range []*player{a, b, c} {
		s.Social.SetMatchTeam(matchKey(match), p.account.ID, 0)
	}
	s.UnlockState()
	at := func(d time.Duration) {
		s.LockState()
		clock = clock.Add(d)
		s.UnlockState()
	}
	leftRanked(f, a, match, true, false)
	at(30 * time.Second)
	leftRanked(f, b, match, true, false)
	at(31 * time.Second)
	leftRanked(f, c, match, true, false)
	for _, want := range []struct {
		p      *player
		leaves int
	}{{a, 1}, {b, 1}, {c, 0}} {
		if got := want.p.account.Profile.CompLeaves; got != want.leaves ||
			content.RatingOf(want.p.account.Profile, "tank") != content.DefaultRating-50 {
			t.Errorf("%s: %d leaves, rating %d; want %d leaves and the loss", want.p.account.Name, got,
				content.RatingOf(want.p.account.Profile, "tank"), want.leaves)
		}
	}
}

// A party with a member suspended from competitive play, or banned for the season, is refused the competitive queues:
// each member's client drops its queue entry and is told why, the suspended one in its own words, the others in the
// group's. Quick Play is not refused.
func TestASuspendedPlayersPartyIsRefusedTheCompetitiveQueues(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	s := f.h.Server
	s.LockState()
	a.account.Profile.CompSuspended = s.Now().Add(time.Hour).Unix()
	competitive := s.Content.Ranked.Current().Card
	s.UnlockState()
	for _, p := range []*player{a, b} {
		p.Collect(200 * time.Millisecond)
	}
	b.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(competitive)})
	for _, want := range []struct {
		p    *player
		text string
	}{{a, "Unable to play while suspended or banned."}, {b, "Unable to play while group member is suspended or banned"}} {
		got := want.p.Collect(300 * time.Millisecond)
		if len(messagesOf(got, jamgroups.Queue, 44202)) != 1 || len(messagesOf(got, jamgroups.Queue, 44201)) != 0 {
			t.Errorf("%s: the queue entry was not dropped", want.p.account.Name)
		}
		told := false
		for _, line := range messagesOf(got, jamgroups.ChatIn, 20400) {
			told = told || isSystemLine(line, want.text)
		}
		if !told {
			t.Errorf("%s was not told %q", want.p.account.Name, want.text)
		}
	}
	if len(f.mm.Queued()) != 0 {
		t.Fatal("the refused party searches")
	}
	s.LockState()
	a.account.Profile.CompSuspended, a.account.Profile.CompBanSeason = 0, s.Content.Ranked.Current().Number
	s.UnlockState()
	b.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(competitive)})
	if len(messagesOf(b.Collect(300*time.Millisecond), jamgroups.Queue, 44202)) != 1 {
		t.Fatal("a party with a member banned for the season was not refused")
	}
	b.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	if got := b.Collect(300 * time.Millisecond); len(messagesOf(got, jamgroups.Queue, 44201)) != 1 {
		t.Fatal("Quick Play was refused too")
	}
}

// A party's leader that leaves a competitive match in play "as group" (the client offers it only outside competitive, so only
// another client sends it) is refused the group leave: it leaves alone, with its own leave, and the member plays on with
// no leave counted.
func TestAGroupLeaveOfACompetitiveMatchIsTheLeadersOwnLeave(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	f.h.Server.LockState()
	open := f.h.Server.Content.Ranked.Current().OpenCard
	f.h.Server.UnlockState()
	if open == 0 {
		t.Fatal("the server's season has no open queue card")
	}
	a, b, match := groupLeave(f, open)
	f.h.Server.LockState()
	placed(a, b)
	f.h.Server.UnlockState()
	// The game server's Left reaches GameLeft as the server's game watch hands it on (app.WatchGame).
	for left := false; !left; {
		select {
		case ev := <-f.h.Game.Events():
			if ev, ok := ev.(gamehost.Left); ok {
				if ev.Account != a.account.ID {
					t.Fatalf("%s was taken out of the match", ev.Name)
				}
				f.h.Server.LockState()
				handlers.GameLeft(f.h.Server, ev)
				f.h.Server.UnlockState()
				left = true
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the leader did not leave")
		}
	}
	if info, _ := f.h.Game.PlayerOf(context.Background(), b.account.ID); info == nil || info.Match != match {
		t.Fatal("the member was taken out of the match")
	}
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	if p := a.account.Profile; p.CompLeaves != 1 || content.RatingOf(p, "open") != content.DefaultRating-50 || p.CompSuspended == 0 {
		t.Errorf("leader: %d leaves, open rating %d, suspended until %d", p.CompLeaves, content.RatingOf(p, "open"), p.CompSuspended)
	}
	if p := b.account.Profile; p.CompLeaves != 0 || content.RatingOf(p, "open") != content.DefaultRating || p.CompSuspended != 0 {
		t.Errorf("member: %d leaves, open rating %d, suspended until %d", p.CompLeaves, content.RatingOf(p, "open"), p.CompSuspended)
	}
}

// Catches (live 2026-12-06, match 1324): a leader's "Leave as group" on a competitive match's end screen, 6 s after the
// post-game cards, refused as a leave in play: the leader went to the menu alone and the party stayed. Once the game is over
// the group leave takes the party out.
func TestAGroupLeaveOfAnOverCompetitiveMatchTakesThePartyOut(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	f.h.Server.LockState()
	open := f.h.Server.Content.Ranked.Current().OpenCard
	f.h.Server.UnlockState()
	if open == 0 {
		t.Fatal("the server's season has no open queue card")
	}
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(open)})
	testutil.WaitFor(t, "the party's match", func() bool {
		ctx := context.Background()
		x, _ := f.h.Game.PlayerOf(ctx, a.account.ID)
		y, _ := f.h.Game.PlayerOf(ctx, b.account.ID)
		return x != nil && y != nil && x.Match == y.Match
	})
	match := matchOf(f, a)
	f.h.Game.GameOver(match)
	a.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{uint64(match[0]), uint64(match[1])}},
		"+0x88": true})
	testutil.WaitFor(t, "both out of the match", func() bool {
		ctx := context.Background()
		x, _ := f.h.Game.PlayerOf(ctx, a.account.ID)
		y, _ := f.h.Game.PlayerOf(ctx, b.account.ID)
		return x == nil && y == nil
	})
}

// Outside competitive the leader's group leave takes every member in its match out with it.
func TestAGroupLeaveOutsideCompetitiveTakesThePartyOut(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b, _ := groupLeave(f, unknownCard)
	testutil.WaitFor(t, "both out of the match", func() bool {
		ctx := context.Background()
		x, _ := f.h.Game.PlayerOf(ctx, a.account.ID)
		y, _ := f.h.Game.PlayerOf(ctx, b.account.ID)
		return x == nil && y == nil
	})
}

// groupLeave puts a party of two in a match of the card's queue, and its leader sends "Leave as group" (52902 with +0x88).
func groupLeave(f *fixture, card uint64) (leader, member *player, match gamehost.MatchID) {
	f.t.Helper()
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(card)})
	testutil.WaitFor(f.t, "the party's match", func() bool {
		ctx := context.Background()
		x, _ := f.h.Game.PlayerOf(ctx, a.account.ID)
		y, _ := f.h.Game.PlayerOf(ctx, b.account.ID)
		return x != nil && y != nil && x.Match == y.Match
	})
	match = matchOf(f, a)
	a.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{uint64(match[0]), uint64(match[1])}},
		"+0x88": true})
	return a, b, match
}

// Catches: a leaver's result (Result.Left, which the game server sends before the Left) taken for a match played to its
// result, so leaving competitive early cost nothing. Alpha's leaver result of the match comes first, then its asked leave:
// the leave is counted, with the loss, and no match is counted towards forgiveness.
func TestALeaversResultIsNoMatchPlayedToItsResult(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	placed(a)
	p := a.account.Profile
	s := f.h.Server
	match := gamehost.MatchID{906, 1}
	s.LockState()
	handlers.GameResult(s, gamehost.Result{Account: a.account.ID, Match: match, Outcome: int(accounts.Loss), Played: 120,
		Ranked: true, Card: s.Content.Ranked.Current().Card, Left: true}, s.Now())
	s.UnlockState()
	leftRanked(f, a, match, true, false)
	if p.CompLeaves != 1 || p.CompCompleted != 0 || content.RatingOf(p, "tank") != content.DefaultRating-50 {
		t.Fatalf("after a leaver's result and its leave: leaves %d, completed %d, tank rating %d", p.CompLeaves,
			p.CompCompleted, content.RatingOf(p, "tank"))
	}
}

// placed gives the players DefaultRating in every competitive queue, so a leave costs rating.
func placed(players ...*player) {
	for _, pl := range players {
		p := pl.account.Profile
		for _, q := range content.QueueNames {
			p.Ratings[q], p.Matches[q] = content.DefaultRating, 10
		}
	}
}

// The server holds the client's group range (1000, 500 with Master, 350 with Grandmaster). A client that skips the
// check is refused without a chat line, as on retail. Placements do not count.
func TestAGroupTooFarApartIsRefusedTheCompetitiveQueue(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	s := f.h.Server
	s.LockState()
	open := s.Content.Ranked.Current().OpenCard
	need := s.Content.Ranked.PlacementsOf("open")
	s.UnlockState()
	for _, p := range []*player{a, b} {
		p.Collect(200 * time.Millisecond)
	}
	queue := func(ra, rb int, placedB bool) (refused, told bool) {
		t.Helper()
		s.LockState()
		// roles left from an earlier role screen must not take anyone out of the open queue's check
		party := s.Social.PartyOf(a.account)
		party.Roles = map[uint64][]uint64{a.account.ID: {1}, b.account.ID: {2}}
		for _, x := range []struct {
			p      *player
			rating int
			placed bool
		}{{a, ra, true}, {b, rb, placedB}} {
			prof := x.p.account.Profile
			delete(prof.Ratings, "open")
			prof.Matches["open"] = 0
			if x.placed {
				prof.Ratings["open"], prof.Matches["open"] = x.rating, need
			}
		}
		s.UnlockState()
		b.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(open)})
		got := b.Collect(300 * time.Millisecond)
		told = len(messagesOf(got, jamgroups.ChatIn, 20400)) > 0
		refused = len(messagesOf(got, jamgroups.Queue, 44202)) == 1
		if !refused {
			b.Send(jamgroups.Matchmake, 44102, jamcodec.Message{"+0x78": lobbytest.QueueKey(open)}) // leave the queue again
			b.Collect(300 * time.Millisecond)
		}
		a.Collect(100 * time.Millisecond)
		return refused, told
	}
	for _, c := range []struct {
		a, b    int
		placedB bool
		refused bool
	}{
		{2000, 2950, true, false},  // 950 apart, Platinum: fine
		{2000, 3100, true, true},   // 1100 apart
		{3600, 3200, true, false},  // Master, 400 apart
		{3600, 3000, true, true},   // Master, 600 apart
		{4100, 3700, true, true},   // Grandmaster, 400 apart
		{4100, 1500, false, false}, // the other one is still in placements
	} {
		refused, told := queue(c.a, c.b, c.placedB)
		if refused != c.refused || told {
			t.Errorf("SR %d and %d (placed %v): refused %v, chat line %v; want refused %v, no chat line", c.a, c.b, c.placedB, refused, told, c.refused)
		}
	}
}

// A player the game server sent home from a match it cancelled (gamehost.Left.Cancelled: a ranked match another player left
// at its start) gets no leave: none in its leave history, none on its competitive record. The same Left not cancelled is
// a leave in the history. Catches: a cancelled match filed a leave for every player who did nothing wrong.
func TestASentHomeFromACancelledMatchIsNoLeave(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	p := a.account.Profile
	s := f.h.Server
	left := func(match gamehost.MatchID, cancelled bool) {
		s.LockState()
		defer s.UnlockState()
		handlers.GameLeft(s, gamehost.Left{Account: a.account.ID, Name: a.account.Name, Match: match, Ranked: true,
			Card: s.Content.Ranked.Current().Card, Role: 2, Cancelled: cancelled})
	}
	left(gamehost.MatchID{911, 1}, true)
	s.LockState()
	s.RankedLeaves[a.account.ID] = lobby.RankedLeave{Match: gamehost.MatchID{913, 1}, Asked: true} // it chose to leave: the other team was gone
	s.UnlockState()
	left(gamehost.MatchID{913, 1}, true)
	if p.LeftGames != 0 || p.CompLeaves != 0 || p.CompSuspended != 0 {
		t.Fatalf("sent home from a cancelled match: leave history %#b, competitive leaves %d, want none", p.LeftGames, p.CompLeaves)
	}
	left(gamehost.MatchID{912, 1}, false)
	if p.LeftGames == 0 {
		t.Fatal("sent home from a match with no result and no cancel: no leave in the history (the control)")
	}
}
