// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"testing"
	"time"

	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
)

// An avoid that ends while the player is online leaves the list: the next refresh sends the list without the player.
func TestAnEndedAvoidLeavesTheListOfAnOnlinePlayer(t *testing.T) {
	tick := make(chan struct{})
	old := menuWait
	menuWait = func(ctx context.Context, d time.Duration) bool {
		if d != offlineRefresh {
			return ctx.Err() == nil
		}
		select {
		case <-tick:
			return true
		case <-ctx.Done():
			return false
		}
	}
	t.Cleanup(func() { menuWait = old })
	h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = mm
		Register(s, mm)
	}, lobby.Settings{})
	bravo, err := h.Registry.Get("Bravo")
	if err != nil {
		t.Fatal(err)
	}
	a := h.Login("Alpha")
	alpha, _ := h.Registry.Get("Alpha")
	h.Server.LockState()
	alpha.Profile.NoteMet("Bravo", time.Now())
	h.Server.UnlockState()
	list := func() int { return len(jamcodec.ListAt(a.Expect(jamgroups.Lobby, avoidedList).Value, "+0x78")) }
	a.Send(jamgroups.SocialOut, avoidPlayer, jamcodec.Message{"+0x78": content.AvoidEntry(bravo.ID)})
	a.Expect(jamgroups.Lobby, avoidDone)
	if n := list(); n != 1 {
		t.Fatalf("20821 after the avoid: %d players", n)
	}
	h.Server.LockState()
	alpha.Profile.Avoids[0].Until = time.Now().Unix() - 1
	h.Server.UnlockState()
	tick <- struct{}{}
	if n := list(); n != 0 {
		t.Fatalf("20821 after the avoid ended: %d players, want none", n)
	}
}
