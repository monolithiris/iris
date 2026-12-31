// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"os"
	"path/filepath"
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
	"openwatch/internal/replays"
)

func TestPinningAnOlderRecordingReturnsAFutureExpiry(t *testing.T) {
	store, err := replays.Open(filepath.Join(t.TempDir(), "replays"), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	var clock atomic.Int64
	clock.Store(time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC).Unix())
	f := &fixture{t: t}
	f.h = lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		s.Clock = func() time.Time { return time.Unix(clock.Load(), 0) }
		s.Replays = lobby.Replays{Store: store, Root: replayRoot, Lookups: replays.NewLookups()}
		f.mm = matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = f.mm
		handlers.Register(s, f.mm)
	}, lobby.Settings{})
	viewer := f.login("Alpha")
	now := f.h.Server.Now()
	fileReplay := func(match gamehost.MatchID, start time.Time) {
		t.Helper()
		file := filepath.Join(t.TempDir(), "match.reel")
		if err := os.WriteFile(file, []byte("prp\x09 a finished reel"), 0o644); err != nil {
			t.Fatal(err)
		}
		f.h.Server.LockState()
		handlers.GameReplaySaved(f.h.Server, f.mm, gamehost.ReplaySaved{
			Match: match, Card: guidname.CardQuickPlay, Map: guidname.MapHanamura, Mode: guidname.ModeAssault,
			Start: start, Seconds: 120, Winner: 1, File: file,
			Players: []gamehost.ReplayPlayer{{Account: viewer.account.ID, Name: viewer.account.Name, Team: 1}},
		})
		f.h.Server.UnlockState()
		viewer.Expect(jamgroups.Replays, 51802)
	}
	fileReplay(replayMatch, now.AddDate(-2, 0, 0))
	uuid := jamcodec.ID16Hi(uint64(replayMatch[0]), uint64(replayMatch[1]))
	pin := func() int64 {
		t.Helper()
		viewer.Send(jamgroups.ReplaysOut, 51905, jamcodec.Message{"+0x78": uuid})
		answer := viewer.Expect(jamgroups.Replays, 51808).Value
		if status := jamcodec.IntAt(answer, "+0x88"); status != 0 {
			t.Fatalf("pin was refused: %v", answer)
		}
		return jamcodec.IntAt(jamcodec.MessageAt(answer, "+0x90"), "+0x10")
	}
	deadline := pin()
	if want := now.Add(replays.PinLifetime).Unix(); deadline != want {
		t.Fatalf("pin returned deadline %d, want %d at server time %d", deadline, want, now.Unix())
	}
	clock.Add(int64(time.Hour / time.Second))
	fileReplay(gamehost.MatchID{replayMatch[0] + 1, replayMatch[1]}, f.h.Server.Now())
	if entry, ok := store.Get([2]uint64{uint64(replayMatch[0]), uint64(replayMatch[1])}); !ok || entry.PinExpiry(viewer.account.ID).Unix() != deadline {
		t.Fatalf("filing a new replay changed the active pin: %v", entry.PinExpiry(viewer.account.ID))
	}
	if got := pin(); got != deadline {
		t.Fatalf("retry changed the existing deadline from %d to %d", deadline, got)
	}
	clock.Store(deadline + 1)
	viewer.Send(jamgroups.ReplaysOut, 51900, jamcodec.Message{})
	if notice := viewer.Expect(jamgroups.Replays, 51809).Value; uuidOf(jamcodec.MessageAt(notice, "+0x78")) != replayMatch || jamcodec.IntAt(notice, "+0x88") != 0 {
		t.Fatalf("expired pin removal: %v", notice)
	}
	if got, want := pin(), f.h.Server.Now().Add(replays.PinLifetime).Unix(); got != want {
		t.Fatalf("repin returned deadline %d, want %d", got, want)
	}
}
