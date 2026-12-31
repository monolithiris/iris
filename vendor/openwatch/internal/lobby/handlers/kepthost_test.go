// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"sync/atomic"
	"testing"

	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
)

// Catches: a game told the server's own address, which behind a tunnel no player reaches, because the sign-in that names the
// player's host ended while the player was online (#740): each match found for that player began a player short.
func TestAPlayerOnlineKeepsItsHostWhenItsSignInEnds(t *testing.T) {
	var ended atomic.Bool
	named := func(host string) func(string) string {
		return func(string) string {
			if ended.Load() {
				return ""
			}
			return host
		}
	}
	f := &fixture{t: t}
	f.h = lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
		s.GameHost, s.ReachHost = named("203.0.113.7"), named("198.51.100.4")
		f.mm = matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
		s.Matchmaker = f.mm
		handlers.Register(s, f.mm)
	}, lobby.Settings{})
	sess := f.h.Server.SessionOf(f.login("Alpha").account.ID)
	ended.Store(true)
	if got := sess.MatchPlayer().Addrs(); got != "203.0.113.7" {
		t.Errorf("the game is told %q, want the host of the ended sign-in", got)
	}
	if got := sess.ReachHost(); got != "198.51.100.4" {
		t.Errorf("voice is told %q, want the host the player dialed", got)
	}
}
