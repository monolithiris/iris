// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"time"

	"testing"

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

// The Tutorial's lobby side, from main (handlers_test.go "the tutorial").

// newTrainee is an account that has neither been offered nor done the tutorial, as a new retail account's record says.
func (f *fixture) newTrainee(name string) *player {
	f.t.Helper()
	account, err := f.h.Registry.Get(name)
	if err != nil {
		f.t.Fatal(err)
	}
	account.Profile.TutorialOffered, account.Profile.TutorialDone = false, false
	account.Profile.HeroSwitchTrainingDone = false
	return f.login(name)
}

// tutorialFlags are the two tutorial flags of a progression record (24300).
func tutorialFlags(m lobbytest.Received) (offered, done bool) {
	record := jamcodec.MessageAt(m.Value, "+0x78")
	return record["+0x78"] == true, record["+0x79"] == true
}

// tutorialOfferState is the Tutorial offer's interface state in a 20812 (content.TutorialUXState), -1 for none.
func tutorialOfferState(m lobbytest.Received) int {
	for _, e := range jamcodec.ListAt(m.Value, "+0x78") {
		if entry, ok := e.(jamcodec.Message); ok && jamcodec.IntAt(entry, "+0x4") == content.TutorialUXState {
			return int(jamcodec.IntAt(entry, "+0x0"))
		}
	}
	return -1
}

// profile is the account's profile, read under the state lock.
func (f *fixture) profile(a *player) accounts.Profile {
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	return *a.account.Profile
}

// From main: the login's progression record carries the account's two tutorial flags: a new trainee's are off, a profile saved
// before the flags existed has both on.
func TestTheLoginsTutorialFlagsFollowTheAccount(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	if offered, done := tutorialFlags(f.newTrainee("Alpha").Expect(jamgroups.ProgressionIn, 24300)); offered || done {
		t.Fatalf("a new trainee's flags: offered %v, done %v", offered, done)
	}
	if offered, done := tutorialFlags(f.login("Bravo").Expect(jamgroups.ProgressionIn, 24300)); !offered || !done {
		t.Fatalf("a profile saved before the flags: offered %v, done %v", offered, done)
	}
}

// From main: the create-game request of kind 3 with flags 4 (the TUTORIAL card) starts the tutorial for the player, who is
// handed off to it (20600), and marks it offered, not done.
func TestTheTutorialRequestStartsTheTutorialAndOffersIt(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.newTrainee("Alpha")
	a.Send(jamgroups.GameRequest, 24000, jamcodec.Message{"+0x78": uint64(3), "+0xA8": uint64(4)})
	a.Expect(jamgroups.Handoff, 20600)
	matchOf(f, a)
	if p := f.profile(a); !p.TutorialOffered || p.TutorialDone {
		t.Fatalf("offered %v, done %v", p.TutorialOffered, p.TutorialDone)
	}
}

func TestARefusedTrainingRequestShowsAnError(t *testing.T) {
	for _, tc := range []struct {
		name                string
		kind                uint64
		offline, missingMap bool
		code                uint64
	}{
		{name: "practice host off", kind: 2, offline: true, code: 32},
		{name: "tutorial host off", kind: 3, offline: true, code: 32},
		{name: "tutorial map missing", kind: 3, missingMap: true, code: 51},
		{name: "practice creation failed", kind: 2, code: 51},
		{name: "tutorial creation failed", kind: 3, code: 51},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var f *fixture
			if tc.missingMap {
				f = newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
			} else {
				f = newFixture(t, matchmaker.Settings{})
			}
			a := f.login("Alpha")
			f.h.Server.LockState()
			if tc.offline {
				f.h.Server.Game = nil
			} else {
				f.h.Server.Game = &fullHost{GameHost: f.h.Server.Game, err: context.DeadlineExceeded}
			}
			f.h.Server.UnlockState()
			a.Send(jamgroups.GameRequest, 24000, jamcodec.Message{"+0x78": tc.kind, "+0xA8": uint64(4)})
			if got := refusal(t, a); got != tc.code {
				t.Errorf("error %d, want %d", got, tc.code)
			}
		})
	}
}

// From main: declining the first-login prompt (22207, interface state 0 set to 1) marks the tutorial offered, not done.
func TestDecliningTheTutorialPromptOffersIt(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.newTrainee("Alpha")
	a.Send(jamgroups.SocialOut, 22207, jamcodec.Message{"+0x78": uint64(0), "+0x7C": uint64(1)})
	testutil.WaitFor(t, "the tutorial offered", func() bool { return f.profile(a).TutorialOffered })
	if f.profile(a).TutorialDone {
		t.Fatal("declining the tutorial did it")
	}
}

func TestHeroSwitchTrainingSavesWithoutCompletingTheTutorial(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.newTrainee("Alpha")
	a.Close()
	testutil.WaitFor(t, "the account to go offline", func() bool { return f.h.Server.SessionOf(a.account.ID) == nil })
	f.h.Server.LockState()
	report := gamehost.Progress{Account: a.account.ID, Match: gamehost.MatchID{4, 5}, HeroSwitchTrainingDone: true}
	handlers.GameProgress(f.h.Server, report)
	handlers.GameProgress(f.h.Server, report)
	f.h.Server.UnlockState()
	saved, err := accounts.LoadOrCreate(a.account.Path, nil)
	if err != nil || !saved.HeroSwitchTrainingDone || saved.TutorialDone || saved.TutorialOffered {
		t.Fatalf("training changed the wrong flags: %+v, %v", saved, err)
	}
}

// Only the Tutorial's result (gamehost.Result.Tutorial, sent at its graph's end) marks the account, a fresh one's flags going from
// off to on: both flags are set, saved, and the progression record goes to the client again at once. User decision 2026-11-03: it
// gives nothing else: no experience (no 24304), no match in the leave history, and leaving the Tutorial marks nothing.
func TestOnlyTheTutorialsResultMarksTheAccountAndGivesNothingElse(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.newTrainee("Alpha")
	if offered, done := tutorialFlags(a.Expect(jamgroups.ProgressionIn, 24300)); offered || done { // the login's
		t.Fatalf("a fresh account's flags at the login: offered %v, done %v", offered, done)
	}
	before := f.profile(a)
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: a.account.ID, Name: "Alpha"}) // left before its end
	f.h.Server.UnlockState()
	if f.profile(a).TutorialDone {
		t.Fatal("leaving the tutorial did it")
	}
	f.h.Server.LockState()
	handlers.GameResult(f.h.Server, gamehost.Result{Account: a.account.ID, Tutorial: true, Played: 600}, time.Unix(1e9, 0))
	f.h.Server.UnlockState()
	if offered, done := tutorialFlags(a.Expect(jamgroups.ProgressionIn, 24300)); !offered || !done {
		t.Fatalf("the record sent again: offered %v, done %v", offered, done)
	}
	if state := tutorialOfferState(a.Expect(jamgroups.Lobby, 20812)); state != 1 { // so the menu it comes back to has no prompt
		t.Fatalf("the interface states sent again: Tutorial offer state %d, want 1", state)
	}
	after := f.profile(a)
	if after.Level != before.Level || after.Experience != before.Experience || after.LeftGames != before.LeftGames {
		t.Fatalf("the Tutorial gave level %d -> %d, experience %d -> %d, leave history %#x -> %#x", before.Level, after.Level,
			before.Experience, after.Experience, before.LeftGames, after.LeftGames)
	}
	for _, m := range a.Flush() {
		if m.ID == 24304 {
			t.Fatal("the Tutorial's result sent the match's progression (24304)")
		}
	}
	saved, err := accounts.LoadOrCreate(a.account.Path, nil)
	if err != nil || !saved.TutorialDone || !saved.TutorialOffered {
		t.Fatalf("the saved profile: %+v, %v", saved, err)
	}
}

// Leaving a queue match before its result records a leave and sends an updated 20813 leaver meter (+0x78 bitmask);
// post-result leaves and non-queue matches are not counted.
func TestLeavingAQueueMatchBeforeItsResultCountsAsALeave(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.newTrainee("Alpha")
	a.Expect(jamgroups.Lobby, 20813) // the login's
	s := f.h.Server
	early, finished := gamehost.MatchID{1, 1}, gamehost.MatchID{2, 2}
	s.LockState()
	handlers.GameLeft(s, gamehost.Left{Account: a.account.ID, Name: "Alpha", Match: gamehost.MatchID{3, 3}}) // no card
	handlers.GameLeft(s, gamehost.Left{Account: a.account.ID, Name: "Alpha", Match: early, Card: 1})
	s.UnlockState()
	if bits, _ := jamcodec.Uint(a.Expect(jamgroups.Lobby, 20813).Value["+0x78"]); bits != 1 {
		t.Fatalf("after the early leave +0x78 = %#x, want 1", bits)
	}
	s.LockState()
	handlers.GameResult(s, gamehost.Result{Account: a.account.ID, Match: finished, Outcome: 1, Played: 60}, time.Unix(1e9, 0))
	handlers.GameLeft(s, gamehost.Left{Account: a.account.ID, Name: "Alpha", Match: finished, Card: 1})
	s.UnlockState()
	if bits, _ := jamcodec.Uint(a.Expect(jamgroups.Lobby, 20813).Value["+0x78"]); bits != 0b10 {
		t.Fatalf("after the result +0x78 = %#x, want 0b10", bits)
	}
	if p := f.profile(a); p.LeftGames != 0b10 {
		t.Fatalf("the profile's history %#x, want 0b10 (the leave after the result is no leave)", p.LeftGames)
	}
}
