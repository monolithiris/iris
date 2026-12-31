// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/replays"
)

func TestStockQuickPlayCardsUseTheirReplayMatchTypes(t *testing.T) {
	rules, err := matchmaker.LoadRules(filepath.Join(lobbytest.FindData(t), "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := replays.Open(filepath.Join(t.TempDir(), "replays"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := replayFixtureWith(t, store, rules)
	viewer := f.login("Alpha")
	for i, tc := range []struct {
		card uint64
		want int64
	}{
		{guidname.CardQuickPlay, 1},
		{0x063000000000006D, 1},
		{0x06300000000000EF, 11}, // Quick Play Classic is an Arcade ruleset.
	} {
		match := gamehost.MatchID{1, int64(i + 1)}
		file := filepath.Join(t.TempDir(), "match.reel")
		if err := os.WriteFile(file, []byte("prp\x09 a finished reel"), 0o644); err != nil {
			t.Fatal(err)
		}
		f.h.Server.LockState()
		handlers.GameReplaySaved(f.h.Server, f.mm, gamehost.ReplaySaved{
			Match: match, Card: tc.card, Map: guidname.MapHanamura, Mode: guidname.ModeAssault,
			Start: f.h.Server.Now().Add(-120 * time.Second), Seconds: 120, Winner: 1, File: file,
			Players: []gamehost.ReplayPlayer{{Account: viewer.account.ID, Name: viewer.account.Name, Team: 1}},
		})
		f.h.Server.UnlockState()
		record := jamcodec.MessageAt(viewer.Expect(jamgroups.Replays, 51802).Value, "+0x78")
		if key, got := uuidOf(jamcodec.MessageAt(record, "+0x98")), jamcodec.IntAt(record, "+0x100"); key != match || got != tc.want {
			t.Errorf("card %#x: replay %v and type %d, want %v and type %d", tc.card, key, got, match, tc.want)
		}
	}
}
