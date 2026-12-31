// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
)

// A party with a member whose game never connected to its last match is refused a queue until a game of that member connects to
// some match. Catches: such a player searching again at once and leaving one match after another a player short.
func TestAPlayerWhoseGameNeverConnectedSearchesAgainOnceOneDoes(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.join(a, b)
	s := f.h.Server
	searches := func() bool {
		t.Helper()
		a.enterQueue()
		a.Flush()
		s.LockState()
		defer s.UnlockState()
		return f.mm.PartyQueued(s.Social.PartyOf(a.account))
	}
	left := gamehost.Left{Account: b.account.ID, Name: "Bravo", Match: gamehost.MatchID{7, 7}, Card: guidname.CardQuickPlay, NoShow: true}

	s.LockState()
	handlers.GameLeft(s, left)
	s.UnlockState()
	a.Flush()
	b.Flush()
	if searches() {
		t.Fatal("the party searches although Bravo's game did not connect to its last match")
	}
	if n := len(messagesOf(b.Flush(), jamgroups.ChatIn, 20400)); n != 1 {
		t.Errorf("Bravo was told why %d times, want once", n)
	}
	s.LockState()
	handlers.GameJoined(s, gamehost.Joined{Account: b.account.ID, Name: "Bravo", Match: gamehost.MatchID{8, 8}})
	s.UnlockState()
	if !searches() {
		t.Error("the party does not search although Bravo's game connected to a match")
	}
}

// Catches: a player who queues again before the wait for its game is over getting a seat in the next match too.
func TestAPlayerWhoseSeatStillWaitsForItsGameDoesNotQueue(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1})
	a := f.login("Alpha")
	s := f.h.Server
	told := func() int {
		a.enterQueue()
		return len(messagesOf(a.Flush(), jamgroups.ChatIn, 20400))
	}
	a.enterQueue()
	a.Expect(jamgroups.Handoff, 20600)
	first := matchOf(f, a)
	a.Flush()
	if n := told(); n != 1 || matchOf(f, a) != first {
		t.Fatalf("Alpha queues again although its seat waits for its game (told %d times, want once)", n)
	}
	s.LockState()
	if f.mm.PartyQueued(s.Social.PartyOf(a.account)) {
		t.Error("Alpha searches although its seat waits for its game")
	}
	s.UnlockState()
	f.h.Game.Connect(a.account.ID)
	if n := told(); n != 0 {
		t.Errorf("Alpha is refused a queue although its game connected (told %d times)", n)
	}
}

// Catches: the wait running out while the player searches already, and the search giving it a seat.
func TestANoShowEndsTheSearchThatBeganBeforeIt(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
	a := f.login("Alpha")
	s := f.h.Server
	a.enterQueue()
	a.Flush()
	s.LockState()
	defer s.UnlockState()
	if !f.mm.PartyQueued(s.Social.PartyOf(a.account)) {
		t.Fatal("Alpha does not search")
	}
	handlers.GameLeft(s, gamehost.Left{Account: a.account.ID, Name: "Alpha", Match: gamehost.MatchID{7, 7}, Card: guidname.CardQuickPlay, NoShow: true})
	if f.mm.PartyQueued(s.Social.PartyOf(a.account)) {
		t.Error("Alpha still searches although its game did not connect to its last match")
	}
}
