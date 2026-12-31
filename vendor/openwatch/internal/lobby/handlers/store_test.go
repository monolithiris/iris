// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
)

// Catches: 26500 failing to return an empty 26400 catalog.
func TestTheShopAlwaysReturnsAnEmptyCatalog(t *testing.T) {
	for _, kind := range []int64{0, 1, 2} {
		h := lobbytest.NewWith(t, lobbytest.FindData(t), func(s *lobby.Server) {
			mm := matchmaker.New(s.MatchEnv(), nil, nil, matchmaker.Settings{})
			s.Matchmaker = mm
			Register(s, mm)
		}, lobby.Settings{})
		a := h.Login("Alpha")
		a.Flush()
		a.Send(jamgroups.StoreQuery, 26500, jamcodec.Message{"+0x7C": uint64(5), "+0x80": kind, "+0x88": "RU"})
		a.Expect(jamgroups.Store, 26404)
		got := a.Expect(jamgroups.Store, 26400)
		if products := jamcodec.ListAt(got.Value, "+0x80"); len(products) != 0 {
			t.Fatalf("kind %d: 26400 lists %d products, want 0: %v", kind, len(products), got.Value)
		}
	}
}
