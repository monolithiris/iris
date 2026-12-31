// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

func TestLegacyEndorsementLevelZeroIsSentAsLevelOneAtLogin(t *testing.T) {
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		Register(s, mm)
	}, lobby.Settings{})
	acc, err := h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"player_name": "Alpha", "endorsement_score": 14.9}`), acc.Profile); err != nil {
		t.Fatal(err)
	}

	got := h.Login("Alpha").Expect(jamgroups.Endorsements, 52002).Value
	level := jamcodec.UintAt(jamcodec.MessageAt(got, "+0x88"), "+0x18")
	score := jamcodec.FloatAt(got, "+0xAC")
	if level != 1 || score != 15 {
		t.Fatalf("52002 level %d and score %v, want 1 and 15", level, score)
	}
}

// Catches: login menu-ready refresh not granting due periodic endorsement streak rewards (24302 + 52007) once, or
// re-granting them on the next login.
func TestLoginMenuRefreshGrantsDueEndorsementStreakRewardsOnce(t *testing.T) {
	old := menuWait
	menuWait = func(ctx context.Context, d time.Duration) bool {
		if d == offlineRefresh {
			<-ctx.Done()
			return false
		}
		return ctx.Err() == nil
	}
	t.Cleanup(func() { menuWait = old })

	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		Register(s, mm)
	}, lobby.Settings{})

	alpha, err := h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	alpha.Profile.EndorsementScore = accounts.EndorsementScoreOf(3)
	alpha.Profile.EndorsementMatches = accounts.EndorsementStreakMinGames
	boxesBefore := len(alpha.Profile.LootBoxes)

	var rewardMsgs, boxSyncs []lobbytest.Received
	for _, got := range h.Login("Alpha").Collect(time.Second) {
		if got.CRC == jamgroups.Endorsements && got.ID == 52007 {
			rewardMsgs = append(rewardMsgs, got)
		}
		if got.CRC == jamgroups.ProgressionIn && got.ID == 24302 {
			boxSyncs = append(boxSyncs, got)
		}
	}
	if len(rewardMsgs) != 1 || len(boxSyncs) != 1 {
		t.Fatalf("expected 1 reward (52007) and 1 24302 sync, got %d rewards / %d syncs", len(rewardMsgs), len(boxSyncs))
	}
	if !jamcodec.BoolAt(rewardMsgs[0].Value, "+0x78") {
		t.Fatalf("52007 show flag = false, want true")
	}
	unlocks := jamcodec.ListAt(rewardMsgs[0].Value, "+0x80")
	if len(unlocks) != 2 {
		t.Fatalf("52007 unlock count = %d, want 2 (level 3)", len(unlocks))
	}
	if got := len(alpha.Profile.LootBoxes) - boxesBefore; got != 2 {
		t.Fatalf("boxes added = %d, want 2", got)
	}
	if alpha.Profile.EndorsementMatches != 0 || alpha.Profile.LastEndorsementReward == 0 {
		t.Fatalf("streak state not reset: matches=%d last=%d", alpha.Profile.EndorsementMatches, alpha.Profile.LastEndorsementReward)
	}
}

// Catches: match completion decay or competitive leave penalty dropping an endorsement level without notifying the
// online client via 52004.
func TestMatchEndorsementDropNotifiesClient(t *testing.T) {
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		Register(s, mm)
	}, lobby.Settings{})

	alpha := h.Login("Alpha")
	bravo := h.Login("Bravo")
	accA, err := h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	accB, err := h.Registry.Get("Bravo")
	if err != nil {
		t.Fatal(err)
	}
	// Login returns once the client has its login messages; the server marks the session logged in after them, and a
	// result or leave before that finds the account offline and sends no 52004.
	for _, acc := range []*accounts.Account{accA, accB} {
		testutil.WaitFor(t, acc.Name+"'s login", func() bool {
			s := h.Server.SessionOf(acc.ID)
			return s != nil && s.LoggedIn()
		})
	}
	// Exact threshold for level 1 (15.0). A match's decay must leave the level there.
	accA.Profile.EndorsementScore = accounts.EndorsementScoreOf(1)
	// Threshold for level 2 (40.0) -> ranked leave penalty (-10.2) drops to level 1.
	accB.Profile.EndorsementScore = accounts.EndorsementScoreOf(2)

	h.Server.LockState()
	GameResult(h.Server, gamehost.Result{
		Account: accA.ID,
		Match:   gamehost.MatchID{10, 1},
		Outcome: int(accounts.Win),
		Played:  120,
		Card:    7,
	}, h.Server.Now())
	leftEarly(h.Server, gamehost.Left{
		Account: accB.ID,
		Match:   gamehost.MatchID{10, 2},
		Card:    7,
		Ranked:  true,
	})
	h.Server.UnlockState()

	for _, got := range alpha.Flush() {
		if got.CRC == jamgroups.Endorsements && got.ID == 52004 {
			t.Errorf("Alpha got a level change to %d at the floor", jamcodec.UintAt(got.Value, "+0x78"))
		}
	}
	levelB := bravo.Expect(jamgroups.Endorsements, 52004)
	if got := jamcodec.UintAt(levelB.Value, "+0x78"); got != 1 {
		t.Fatalf("Bravo 52004 level = %d, want 1", got)
	}
}
