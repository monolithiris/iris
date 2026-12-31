// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

const (
	waitingDeathmatch = uint64(0x0630000000000105)
	waitingSkirmish   = uint64(0x0630000000000108)
)

func TestWhileYouWaitAdvertisesHostedCards(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		fixture func(*testing.T, matchmaker.Settings) *fixture
		want    []any
	}{
		{"map install", newFixture, []any{waitingSkirmish, waitingDeathmatch}},
		{"no map install", func(t *testing.T, settings matchmaker.Settings) *fixture {
			return newFixtureOver(t, settings, lobby.Settings{}, nil)
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.fixture(t, matchmaker.Settings{})
			got := jamcodec.ListAt(f.login("Alpha").Expect(jamgroups.Arcade, 39803).Value, "+0x78")
			if !slices.Equal(got, tc.want) {
				t.Fatalf("While You Wait cards = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWhileYouWaitStartsAPlayableMatchWithoutPoppingQueue(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	var now atomic.Int64
	now.Store(lobbytest.Now)
	f.mm.Now = func() time.Time { return time.Unix(now.Load(), 0) }
	a, b := f.login("Alpha"), f.login("Bravo")
	searchAs(a, 1)
	searchAs(b, 1)
	for _, p := range []*player{a, b} {
		testutil.WaitFor(t, "player searching Quick Play", func() bool {
			return f.mm.Queued()[p.account.ID] == guidname.CardQuickPlay
		})
		p.Send(jamgroups.Matchmake, 44101, jamcodec.Message{"+0x78": lobbytest.QueueKey(waitingDeathmatch)})
		p.Expect(jamgroups.Handoff, 20600)
		if got := f.mm.Queued()[p.account.ID]; got != guidname.CardQuickPlay {
			t.Fatalf("%s queue = 0x%X after handoff", p.account.Name, got)
		}
	}

	a.Send(jamgroups.Matchmake, 44101, jamcodec.Message{"+0x78": lobbytest.QueueKey(waitingDeathmatch)})
	for _, msg := range a.Flush() {
		if msg.CRC == jamgroups.Handoff && msg.ID == 20600 || msg.CRC == jamgroups.Queue && msg.ID == 44201 {
			t.Fatalf("a repeated join changed the active side room: %+v", msg)
		}
	}
	if aMatch, bMatch := matchOf(f, a), matchOf(f, b); aMatch != bMatch {
		t.Fatalf("players got separate Deathmatch rooms %v and %v", aMatch, bMatch)
	}
	matches, err := f.h.Game.Snapshot(t.Context())
	if err != nil || len(matches) != 1 || matches[0].Map != "Deathmatch" || matches[0].Card != 0 {
		t.Fatalf("waiting room = %+v, %v", matches, err)
	}
	if spec, ok := f.h.Game.MatchSpec(matches[0].Match); !ok || spec.RulesCard != waitingDeathmatch {
		t.Fatalf("waiting room spec = %+v, want the Deathmatch rules card", spec)
	}

	s := f.h.Server
	now.Add(31)
	s.LockState()
	handlers.GameLeft(s, gamehost.Left{Account: a.account.ID, Match: matches[0].Match})
	s.UnlockState()
	if got := jamcodec.FloatAt(expectMainQueue(t, a), "+0x50"); got != 31 {
		t.Fatalf("queue elapsed = %g s after returning, want 31 s", got)
	}
}

func TestLeavingWhileYouWaitKeepsThePartySearching(t *testing.T) {
	t.Parallel()
	for _, via := range []string{"leave dialog", "direct leave"} {
		t.Run(via, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
			a, b := f.login("Alpha"), f.login("Bravo")
			f.join(a, b)
			key := lobbytest.QueueKey(unknownCard)
			a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": key})
			testutil.WaitFor(t, "the party searches", func() bool { return f.mm.Waiting() == 2 })
			a.Send(jamgroups.Matchmake, 44101, jamcodec.Message{"+0x78": lobbytest.QueueKey(waitingSkirmish)})
			a.Expect(jamgroups.Handoff, 20600)
			b.Expect(jamgroups.Handoff, 20600)
			match := matchOf(f, b)
			f.h.Game.Connect(b.account.ID)
			switch via {
			case "leave dialog":
				b.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{"+0x78": jamcodec.Message{
					"+0x0": []any{uint64(match[0]), uint64(match[1])},
				}})
			case "direct leave":
				b.Send(jamgroups.OutConnect, 21801, jamcodec.Message{})
			}
			settled(b)
			if n := f.members(a.account); n != 2 || f.mm.Waiting() != 2 {
				t.Fatalf("after leaving the side game: %d party members, %d still searching, want 2 each", n, f.mm.Waiting())
			}
			if exits := messagesOf(a.Flush(), jamgroups.Queue, 44202); len(exits) != 0 {
				t.Fatalf("a party member got a queue exit: %v", exits)
			}
			f.h.Game.Disconnect(b.account.ID)
			s := f.h.Server
			s.LockState()
			handlers.GameLeft(s, gamehost.Left{Account: b.account.ID, Match: match})
			s.UnlockState()
			entry := jamcodec.MessageAt(b.Expect(jamgroups.Queue, 44201).Value, "+0x78")
			if card := modeGUIDOfQueueEntry(entry); card != unknownCard || jamcodec.BoolAt(entry, "+0x56") {
				t.Fatalf("return from the side game sent the wrong queue entry: %v", entry)
			}
			if n := f.mm.Waiting(); n != 2 {
				t.Fatalf("%d players searching after the side seat vacated, want 2", n)
			}
		})
	}
}

// A While You Wait Skirmish room starts with no queue card and the Skirmish card's rules (MapSpec.RulesCard); retail's Skirmish
// card has m_endorsementsEnabled off, so the lobby refuses an endorsement after it by the rules card the results carry.
func TestAnEndorsementAfterAWhileYouWaitSkirmishIsRefused(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	for _, p := range []*player{a, b} {
		searchAs(p, 1)
		testutil.WaitFor(t, "player searching Quick Play", func() bool {
			return f.mm.Queued()[p.account.ID] == guidname.CardQuickPlay
		})
		p.Send(jamgroups.Matchmake, 44101, jamcodec.Message{"+0x78": lobbytest.QueueKey(waitingSkirmish)})
		p.Expect(jamgroups.Handoff, 20600)
	}
	match := matchOf(f, a)
	spec, ok := f.h.Game.MatchSpec(match)
	if !ok || spec.RulesCard != waitingSkirmish || matchOf(f, b) != match {
		t.Fatalf("waiting room spec = %+v, want one Skirmish room for both", spec)
	}
	s := f.h.Server
	s.LockState()
	for _, p := range []*player{a, b} {
		handlers.GameResult(s, gamehost.Result{Account: p.account.ID, Match: match, Team: 1, Outcome: 1, Played: 300,
			RulesCard: spec.RulesCard, Map: spec.MapGUID}, s.Now())
	}
	s.UnlockState()
	if endorseOf(a, b, match, guidname.IdentifierEndorsementSportsmanship) {
		t.Fatal("an endorsement after a While You Wait Skirmish match was taken")
	}
}

func TestWhileYouWaitRejectsOtherCardsAndPlayersWithoutAnActiveQueue(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	var now atomic.Int64
	now.Store(lobbytest.Now)
	f.mm.Now = func() time.Time { return time.Unix(now.Load(), 0) }
	a := f.login("Alpha")
	a.Send(jamgroups.Matchmake, 44101, jamcodec.Message{"+0x78": lobbytest.QueueKey(waitingSkirmish)})
	a.Flush()
	searchAs(a, 1)
	testutil.WaitFor(t, "player searching Quick Play", func() bool {
		return f.mm.Queued()[a.account.ID] == guidname.CardQuickPlay
	})
	settled(a)
	now.Add(23)
	a.Send(jamgroups.Matchmake, 44101, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
	if got := jamcodec.FloatAt(expectMainQueue(t, a), "+0x50"); got != 23 {
		t.Fatalf("queue elapsed = %g s after refusing the side room, want 23 s", got)
	}
	if matches, err := f.h.Game.Snapshot(t.Context()); err != nil || len(matches) != 0 {
		t.Fatalf("unexpected waiting room: %+v, %v", matches, err)
	}
}

func TestWhileYouWaitLeavesTheSideGameWhenTheMainQueuePops(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b := f.login("Alpha"), f.login("Bravo")
	searchAs(a, 1)
	testutil.WaitFor(t, "Alpha searching", func() bool {
		return f.mm.Queued()[a.account.ID] == guidname.CardQuickPlay
	})
	a.Send(jamgroups.Matchmake, 44101, jamcodec.Message{"+0x78": lobbytest.QueueKey(waitingSkirmish)})
	a.Expect(jamgroups.Handoff, 20600)
	side := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)

	searchAs(b, 2)
	a.Expect(jamgroups.Queue, 44202)
	a.Expect(jamgroups.MatchLobby, 53000)
	if going, err := f.h.Game.GoingHome(t.Context(), a.account.ID, side); err != nil || !going {
		t.Fatalf("move from side match: going = %v, error = %v", going, err)
	}
	f.h.Game.Disconnect(a.account.ID)
	s := f.h.Server
	s.LockState()
	handlers.GameLeft(s, gamehost.Left{Account: a.account.ID, Match: side})
	s.UnlockState()

	deadline := time.Now().Add(10 * time.Second)
	for {
		msg, ok := a.Next(time.Until(deadline))
		if !ok {
			t.Fatal("main match handoff did not arrive")
		}
		if msg.CRC == jamgroups.Queue && msg.ID == 44201 {
			t.Fatal("the side match restored a main queue that had already popped")
		}
		if msg.CRC == jamgroups.Handoff && msg.ID == 20600 {
			break
		}
	}
	b.Expect(jamgroups.Handoff, 20600)
	if main := matchOf(f, a); main == side || main != matchOf(f, b) {
		t.Fatalf("main match = %v after leaving side match %v", main, side)
	}
}

func TestWhileYouWaitReplacesAnEndedRoom(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	searchAs(a, 1)
	testutil.WaitFor(t, "Alpha searching", func() bool {
		return f.mm.Queued()[a.account.ID] == guidname.CardQuickPlay
	})
	request := jamcodec.Message{"+0x78": lobbytest.QueueKey(waitingDeathmatch)}
	a.Send(jamgroups.Matchmake, 44101, request)
	a.Expect(jamgroups.Handoff, 20600)
	before := matchOf(f, a)
	f.h.Game.Disconnect(a.account.ID)
	s := f.h.Server
	s.LockState()
	handlers.GameLeft(s, gamehost.Left{Account: a.account.ID, Match: before})
	s.UnlockState()

	a.Send(jamgroups.Matchmake, 44101, request)
	a.Expect(jamgroups.Handoff, 20600)
	if after := matchOf(f, a); after == before {
		t.Fatalf("joined an ended room %v", before)
	}
}

// A rejected side request or return from a side room restores the original entry without its waiting-room flag.
func expectMainQueue(t *testing.T, p *player) jamcodec.Message {
	t.Helper()
	entry := jamcodec.MessageAt(p.Expect(jamgroups.Queue, 44201).Value, "+0x78")
	if card := modeGUIDOfQueueEntry(entry); card != guidname.CardQuickPlay || jamcodec.BoolAt(entry, "+0x56") {
		t.Fatalf("queue entry = %v, want active Quick Play", entry)
	}
	return entry
}

func modeGUIDOfQueueEntry(entry jamcodec.Message) uint64 {
	key := jamcodec.MessageAt(jamcodec.MessageAt(entry, "+0x0"), "+0x0")
	return jamcodec.UintAt(key, "+0x0")
}
