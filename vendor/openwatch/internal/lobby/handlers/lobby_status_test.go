// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"testing"

	"openwatch/internal/jamgroups"
	"openwatch/internal/jamhandshake"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

func TestLobbyStatusCountsSignedInPlayers(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	check := func(want int) {
		t.Helper()
		status, err := jamhandshake.GetLobbyStatus(context.Background(), f.h.Addr)
		if err != nil || !status.HasPlayers || status.Players != want {
			t.Fatalf("lobby status = %+v, %v, want %d players", status, err, want)
		}
	}
	check(0)
	alpha := f.login("Alpha")
	check(1)
	bravo := f.login("Bravo")
	check(2)

	createRoom(alpha, "Status test")
	alpha.Expect(jamgroups.MatchLobby, 53002)
	startedSpec(f, alpha)
	check(2)

	alpha.Close()
	testutil.WaitFor(t, "the lobby session to close", func() bool {
		return f.h.Server.SessionOf(alpha.account.ID) == nil
	})
	check(1)
	bravo.Close()
	testutil.WaitFor(t, "the last lobby session to close", func() bool {
		return f.h.Server.SessionOf(bravo.account.ID) == nil
	})
	check(0)
}
