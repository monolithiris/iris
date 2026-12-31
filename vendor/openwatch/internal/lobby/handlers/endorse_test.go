// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
)

// played files each player's result of a match, with the seconds played, as the game server's gamehost.Result does.
func played(f *fixture, match gamehost.MatchID, seconds float64, players ...*player) {
	playedAt(f, match, seconds, f.h.Server.Now(), players...)
}

func playedAt(f *fixture, match gamehost.MatchID, seconds float64, at time.Time, players ...*player) {
	f.t.Helper()
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	for _, p := range players {
		handlers.GameResult(f.h.Server, gamehost.Result{Account: p.account.ID, Match: match, Team: 1, Outcome: 1, Played: seconds,
			Card: guidname.CardQuickPlay, Map: guidname.MapHanamura}, at)
	}
}

func TestOnlySportsmanshipCanBeGivenToAnOpponent(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	match := gamehost.MatchID{1, 1}
	played(f, match, 300, a, b)
	f.h.Server.LockState()
	handlers.GameResult(f.h.Server, gamehost.Result{Account: c.account.ID, Match: match, Team: 2, Played: 300,
		Card: guidname.CardQuickPlay, Map: guidname.MapHanamura}, f.h.Server.Now())
	f.h.Server.UnlockState()

	for _, category := range []uint64{guidname.IdentifierEndorsementGoodTeammate, guidname.IdentifierEndorsementShotCaller} {
		if endorseOf(a, c, match, category) {
			t.Errorf("accepted opponent endorsement %#x", category)
		}
	}
	if !endorseOf(a, c, match, guidname.IdentifierEndorsementSportsmanship) || !endorseOf(a, b, match, guidname.IdentifierEndorsementGoodTeammate) {
		t.Fatal("refused an eligible endorsement")
	}
}

func TestAnEndorsementUsesTheGiversCurrentFriendsList(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	match := gamehost.MatchID{1, 1}
	played(f, match, 300, a, b)
	s := f.h.Server
	s.LockState()
	err := s.Social.AcceptFriend(a.account, b.account)
	s.UnlockState()
	if err != nil {
		t.Fatal(err)
	}
	const category = guidname.IdentifierEndorsementGoodTeammate
	if endorseOf(a, b, match, category) {
		t.Fatal("accepted an endorsement of a friend")
	}
	s.LockState()
	err = s.Social.RemoveFriend(a.account, b.account)
	s.UnlockState()
	if err != nil {
		t.Fatal(err)
	}
	if !endorseOf(a, b, match, category) {
		t.Fatal("refused an endorsement after the friendship ended")
	}
}

func TestEarlyResultsDoNotReplaceACompletedMatchForEndorsements(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	played(f, gamehost.MatchID{1, 1}, 300, a, b)
	early := gamehost.MatchID{2, 1}
	f.h.Server.LockState()
	for _, p := range []*player{a, c} {
		handlers.GameResult(f.h.Server, gamehost.Result{Account: p.account.ID, Match: early, Team: 1, Played: 300, Left: true,
			Card: guidname.CardQuickPlay, Map: guidname.MapHanamura}, f.h.Server.Now().Add(time.Second))
	}
	f.h.Server.UnlockState()

	if endorseOf(a, c, early, guidname.IdentifierEndorsementSportsmanship) {
		t.Error("accepted an endorsement from the unfinished match")
	}
	if !endorseOf(a, b, gamehost.MatchID{1, 1}, guidname.IdentifierEndorsementSportsmanship) {
		t.Error("rejected an endorsement from the completed match")
	}
}

func TestAnEndorsementIsRefusedWhenTheRecipientProfileCannotBeSaved(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	match := gamehost.MatchID{1, 1}
	played(f, match, 300, a, b)
	f.h.Server.LockState()
	path := b.account.Path
	b.account.Path = filepath.Join(t.TempDir(), "missing", "bravo.json")
	f.h.Server.UnlockState()
	const category = guidname.IdentifierEndorsementSportsmanship
	if endorseOf(a, b, match, category) {
		t.Error("accepted an endorsement whose recipient profile could not be saved")
	}
	f.h.Server.LockState()
	b.account.Path = path
	count := b.account.Profile.Endorsed[guid.Format(category)]
	given := a.account.Profile.GivenInMatch(match)
	f.h.Server.UnlockState()
	saved, err := accounts.LoadOrCreate(a.account.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 || given != 0 || saved.GivenInMatch(match) != 0 {
		t.Errorf("failed endorsement still counts: received %d, given %d, saved %d", count, given, saved.GivenInMatch(match))
	}
	if !endorseOf(a, b, match, category) {
		t.Fatal("refused a retry after fixing the recipient profile path")
	}
}

func TestAnEndorsementUsesTheLatestCompletedMatchID(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	now := f.h.Server.Now()
	old, recent := gamehost.MatchID{1, 1}, gamehost.MatchID{1, 2}
	playedAt(f, old, 300, now.Add(-time.Minute), a, b)
	playedAt(f, recent, 300, now, a, b)
	const category = guidname.IdentifierEndorsementSportsmanship
	for _, match := range []gamehost.MatchID{{}, old, {recent[0], recent[1] + 1}} {
		if endorseOf(a, b, match, category) {
			t.Errorf("accepted endorsement under %v, want %v", match, recent)
		}
	}
	if !endorseOf(a, b, recent, category) {
		t.Fatal("refused a gift in the latest match")
	}
}

func TestAnExpiredMatchIsNotReopenedByARepeatedResult(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	match := gamehost.MatchID{1, 1}
	at := f.h.Server.Now().Add(-accounts.EndorseWithin * time.Second)
	playedAt(f, match, 300, at, a, b)
	played(f, match, 300, b)
	if endorseOf(a, b, match, guidname.IdentifierEndorsementSportsmanship) {
		t.Fatal("accepted an endorsement at the expiration time")
	}
}

func TestAnOfflinePlayerKeepsAnEndorsement(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	match := gamehost.MatchID{1, 1}
	played(f, match, 300, a, b)
	sess := f.h.Server.SessionOf(b.account.ID)
	b.Close()
	sessionGone(t, f, sess)
	const category = guidname.IdentifierEndorsementGoodTeammate
	if !endorseOf(a, b, match, category) {
		t.Fatal("refused an endorsement of a player who went offline after playing")
	}
	saved, err := accounts.LoadOrCreate(b.account.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.Endorsed[guid.Format(category)]; got != 1 {
		t.Fatalf("offline profile has %d endorsements, want 1", got)
	}
}

func TestAnEndorsementIsOnlyGivenOncePerMatch(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	match := gamehost.MatchID{1, 1}
	played(f, match, 300, a, b)
	f.h.Server.LockState()
	a.account.Profile.EndorsementsGiven = []accounts.EndorsementGiven{{
		Account: b.account.ID, Match: match, Time: f.h.Server.Now().Unix() - accounts.EndorseAgainAfter,
	}}
	f.h.Server.UnlockState()
	if endorseOf(a, b, match, guidname.IdentifierEndorsementGoodTeammate) {
		t.Fatal("accepted a second endorsement in the same match after the recipient cooldown")
	}
}

// endorseOf sends 52100 as the endorse screen does and returns whether the answer (52000) took it.
func endorseOf(giver, target *player, match gamehost.MatchID, category uint64) bool {
	giver.Send(jamgroups.EndorsementsOut, 52100, jamcodec.Message{
		"+0x78": id16(target.account), "+0x88": jamcodec.ID16(0), "+0x98": 1,
		"+0xA0": jamcodec.ID16Hi(uint64(match[0]), uint64(match[1])), "+0xB0": category, "+0xB8": false,
	})
	answer := giver.Expect(jamgroups.Endorsements, 52000)
	return jamcodec.BoolAt(answer.Value, "+0xB0")
}

// Catches: a modified client endorsing after a match on a queue card that has endorsements off (Play vs AI, the card's
// m_endorsementsEnabled is 0): the client offers no endorse screen there, so the lobby refuses the gift as well.
func TestAnEndorsementAfterPlayVsAIIsRefused(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	match := gamehost.MatchID{1, 1}
	f.h.Server.LockState()
	for _, p := range []*player{a, b} {
		handlers.GameResult(f.h.Server, gamehost.Result{Account: p.account.ID, Match: match, Team: 1, Outcome: 1, Played: 300,
			Card: guidname.CardPlayVsAIAILevel2, Map: guidname.MapHanamura}, f.h.Server.Now())
	}
	f.h.Server.UnlockState()
	if endorseOf(a, b, match, guidname.IdentifierEndorsementSportsmanship) {
		t.Fatal("an endorsement after a Play vs AI match was taken")
	}
}

// Catches: an endorsement given after a match thrown away, or not reaching the endorsed player's record and notice.
func TestAnEndorsementAfterAMatchIsKeptAndReachesTheTarget(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	played(f, gamehost.MatchID{1, 1}, 300, a, b)
	if !endorseOf(a, b, gamehost.MatchID{1, 1}, guidname.IdentifierEndorsementSportsmanship) {
		t.Fatal("the endorsement was refused")
	}
	notice := b.Expect(jamgroups.Endorsements, 52003)
	if got := jamcodec.UintAt(notice.Value, "+0x88"); got != guidname.IdentifierEndorsementSportsmanship {
		t.Fatalf("52003 names category %016X", got)
	}
	f.h.Server.LockState()
	count := b.account.Profile.Endorsed[guid.Format(guidname.IdentifierEndorsementSportsmanship)]
	score := b.account.Profile.EndorsementScore
	given := a.account.Profile.GivenInMatch(gamehost.MatchID{1, 1})
	f.h.Server.UnlockState()
	// The match kept the score at 15. The endorsement added 1.
	if count != 1 || math.Abs(score-16) > 1e-9 || given != 1 {
		t.Fatalf("received %d, score %v, given %d", count, score, given)
	}
}

// Catches: more than EndorsementsPerMatch endorsements in one match, or the same player endorsed again within 12 hours.
func TestEndorsementsPastTheLimitsAreRefused(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c, d, e := f.login("Alpha"), f.login("Bravo"), f.login("Charlie"), f.login("Delta"), f.login("Echo")
	old, recent := gamehost.MatchID{1, 1}, gamehost.MatchID{2, 1}
	playedAt(f, old, 300, f.h.Server.Now().Add(-time.Minute), a, b, c, d, e)
	for _, target := range []*player{b, c, d} {
		if !endorseOf(a, target, old, guidname.IdentifierEndorsementSportsmanship) {
			t.Fatalf("the endorsement of %s was refused", target.account.Name)
		}
	}
	if endorseOf(a, e, old, guidname.IdentifierEndorsementSportsmanship) {
		t.Fatal("a fourth endorsement in one match was taken")
	}
	played(f, recent, 300, a, b, e)
	if endorseOf(a, b, recent, guidname.IdentifierEndorsementGoodTeammate) {
		t.Fatal("the same player was endorsed again within 12 hours")
	}
	if !endorseOf(a, e, recent, guidname.IdentifierEndorsementGoodTeammate) {
		t.Fatal("the previous match's gifts blocked a new recipient")
	}
}

// Catches: a player endorsing itself, a player not in its last match, or one who played less than a minute of it.
func TestEndorsingSelfAStrangerOrABriefPlayerIsRefused(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, stranger := f.login("Alpha"), f.login("Bravo"), f.login("Zulu")
	played(f, gamehost.MatchID{1, 1}, 300, a)
	played(f, gamehost.MatchID{1, 1}, 30, b)
	for _, target := range []*player{a, stranger, b} {
		if endorseOf(a, target, gamehost.MatchID{1, 1}, guidname.IdentifierEndorsementSportsmanship) {
			t.Fatalf("the endorsement of %s was taken", target.account.Name)
		}
	}
}

// Catches: the endorsement level not rising when the score reaches the next level's threshold.
func TestTheEndorsementLevelRisesAtItsThreshold(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.h.Server.LockState()
	b.account.Profile.EndorsementScore = 39.5 // level 2 starts at 40 (0CA/0x168 m_levels.2); the match takes 0.1
	f.h.Server.UnlockState()
	played(f, gamehost.MatchID{1, 1}, 300, a, b)
	if !endorseOf(a, b, gamehost.MatchID{1, 1}, guidname.IdentifierEndorsementShotCaller) {
		t.Fatal("the endorsement was refused")
	}
	level := b.Expect(jamgroups.Endorsements, 52004)
	if got := jamcodec.IntAt(level.Value, "+0x78"); got != 2 {
		t.Fatalf("52004 level %d", got)
	}
	b.Expect(jamgroups.Endorsements, 52002)
}
