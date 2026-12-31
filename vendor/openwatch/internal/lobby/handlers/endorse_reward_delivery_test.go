// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
)

func TestLoginRetriesEndorsementRewardWhenProfileSaveFails(t *testing.T) {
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
	acc, err := h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	acc.Profile.EndorsementScore = accounts.EndorsementScoreOf(3)
	acc.Profile.EndorsementMatches = accounts.EndorsementStreakMinGames
	boxesBefore, nextIDBefore := len(acc.Profile.LootBoxes), acc.Profile.NextBoxID
	savePath := acc.Path
	acc.Path = filepath.Join(t.TempDir(), "missing", "Alpha.json")

	client := h.Login("Alpha")
	for _, got := range client.Collect(time.Second) {
		if got.CRC == jamgroups.Endorsements && got.ID == 52007 ||
			got.CRC == jamgroups.ProgressionIn && got.ID == 24302 {
			t.Errorf("got reward message %d although the profile could not be saved", got.ID)
		}
	}
	client.Close()

	h.Server.LockState()
	stateAfterFailure := *acc.Profile
	acc.Path = savePath
	h.Server.UnlockState()
	if got := len(stateAfterFailure.LootBoxes); got != boxesBefore {
		t.Errorf("boxes after failed save = %d, want %d", got, boxesBefore)
	}
	if stateAfterFailure.NextBoxID != nextIDBefore ||
		stateAfterFailure.EndorsementMatches != accounts.EndorsementStreakMinGames ||
		stateAfterFailure.LastEndorsementReward != 0 {
		t.Errorf("failed save changed the reward state: next box %d, matches %d, last reward %d",
			stateAfterFailure.NextBoxID, stateAfterFailure.EndorsementMatches, stateAfterFailure.LastEndorsementReward)
	}
	if t.Failed() {
		return
	}

	reward := h.Login("Alpha").Expect(jamgroups.Endorsements, 52007).Value
	unlocks := jamcodec.ListAt(reward, "+0x80")
	if len(unlocks) != 2 {
		t.Fatalf("unlock count after retry = %d, want 2", len(unlocks))
	}
	for _, unlock := range unlocks {
		if unlock != accounts.EndorsementRewardUnlock {
			t.Errorf("unlock after retry = %v, want %016x", unlock, accounts.EndorsementRewardUnlock)
		}
	}
	persisted, err := accounts.LoadOrCreate(savePath, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(persisted.LootBoxes); got != boxesBefore+2 {
		t.Errorf("persisted boxes after retry = %d, want %d", got, boxesBefore+2)
	}
	if persisted.EndorsementMatches != 0 || persisted.LastEndorsementReward == 0 {
		t.Errorf("persisted reward state after retry: matches %d, last reward %d",
			persisted.EndorsementMatches, persisted.LastEndorsementReward)
	}
}
