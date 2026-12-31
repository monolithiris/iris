// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"testing"
	"time"

	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// A player with no session when its match was cancelled, for a cheater or for an admin's match (its game dropped, and it could rejoin),
// gets the notice at its next login, and only at that one. Catches: a game that comes back to a Rejoin Match that is gone, with nothing said.
func TestAPlayerWhoWasAwayHearsOfTheCancelAtItsLogin(t *testing.T) {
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
	away, err := h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	for _, cheater := range []uint64{0xC4EA7, 0} {
		h.Server.LockState()
		match := gamehost.MatchID{77, 1}
		h.Server.Rejoins[away.ID] = lobby.Rejoin{Left: gamehost.Left{Account: away.ID, Match: match, Ranked: true, Dropped: true}}
		GameCancelled(h.Server, gamehost.Cancelled{Match: match, Cheater: cheater, Accounts: []uint64{0xC4EA7}})
		h.Server.UnlockState()
		for i, want := range []int{1, 0} {
			notices := 0
			client := h.Login("Alpha")
			end := time.Now().Add([]time.Duration{time.Second, 10 * time.Second}[want]) // none is waited for a second, one is there sooner
			for time.Now().Before(end) && (want == 0 || notices < want) {
				got, _ := client.Next(time.Until(end))
				switch {
				case got.CRC == jamgroups.Ranked && got.ID == rankedCheater:
					notices++
					if id := jamcodec.UintAt(jamcodec.MessageAt(got.Value, "+0x78"), "+0x0"); id != cheater {
						t.Errorf("the notice names %X, want %X", id, cheater)
					}
				case got.ID == lobby.NoticeMessage && jamcodec.StringAt(got.Value, "+0x78") == abortedForAdmin:
					notices++
					if cheater != 0 {
						t.Error("the cancel of a cheater's match tells of an admin's")
					}
				}
			}
			if notices != want {
				t.Errorf("cheater %X, login %d: %d notices, want %d", cheater, i+1, notices, want)
			}
			client.Close()
			testutil.WaitFor(t, "Alpha gone", func() bool { return h.Server.SessionOf(away.ID) == nil })
		}
	}
}
