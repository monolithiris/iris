// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// queueApart puts two players, each a party of their own, in a queue of the card and waits for their match.
func queueApart(f *fixture, card uint64, a, b *player) gamehost.MatchID {
	f.t.Helper()
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(card)})
	b.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(card)})
	testutil.WaitFor(f.t, "their match", func() bool {
		ctx := context.Background()
		x, _ := f.h.Game.PlayerOf(ctx, a.account.ID)
		y, _ := f.h.Game.PlayerOf(ctx, b.account.ID)
		return x != nil && y != nil && x.Match == y.Match
	})
	return matchOf(f, a)
}

// ids are the competitive and progression messages among those received, in order.
func ids(got []lobbytest.Received) []uint32 {
	var out []uint32
	for _, m := range got {
		switch m.ID {
		case 36300, 36301, 36302, 24304, 24308:
			out = append(out, m.ID)
		}
	}
	return out
}

func find(t *testing.T, got []lobbytest.Received, id uint32) jamcodec.Message {
	t.Helper()
	for _, m := range got {
		if m.ID == id {
			return m.Value
		}
	}
	t.Fatalf("no %d among %v", id, ids(got))
	return nil
}

// A competitive match from queue to result: the hidden ratings move, each player gets a placement pin, the winner gets
// points, and 36302, 36300, 24308 and 36301 come before 24304. A placed player's next match moves SR.
func TestACompetitiveMatchMovesTheRatings(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b := f.login("Alpha"), f.login("Bravo")
	s := f.h.Server
	s.LockState()
	open := s.Content.Ranked.Current().OpenCard
	need := s.Content.Ranked.PlacementsOf("open")
	s.UnlockState()
	if open == 0 || need != 10 {
		t.Fatalf("open queue card 0x%X, %d placements; want a card and 10", open, need)
	}
	match := queueApart(f, open, a, b)
	// the client finds its rating records by the platform and pool of 53000
	wire, err := s.Schemas.Encode(jamgroups.MatchLobby, 53000, handlers.LobbyStateMessage(match))
	if err != nil {
		t.Fatal(err)
	}
	state, err := s.Schemas.Decode(jamgroups.MatchLobby, 53000, wire, true)
	if err != nil {
		t.Fatal(err)
	}
	key := jamcodec.MessageAt(jamcodec.MessageAt(state, "+0x78"), "+0x0")
	if jamcodec.IntAt(key, "+0x24") != content.PCPlatform || jamcodec.IntAt(key, "+0x28") != content.PCPool {
		t.Fatalf("53000 on the wire has no rating keys: %v", key)
	}
	a.Flush()
	b.Flush()
	pa, pb := a.account.Profile, b.account.Profile
	pointsBefore := pa.CompPoints

	s.LockState()
	handlers.GameResult(s, gamehost.Result{Account: a.account.ID, Match: match, Outcome: int(accounts.Win), Played: 600,
		Ranked: true, Card: open}, s.Now())
	handlers.GameResult(s, gamehost.Result{Account: b.account.ID, Match: match, Outcome: int(accounts.Loss), Played: 600,
		Ranked: true, Card: open}, s.Now())
	s.UnlockState()

	got := a.Collect(500 * time.Millisecond)
	order := ids(got)
	at := map[uint32]int{}
	for i, id := range order {
		if _, ok := at[id]; !ok {
			at[id] = i
		}
	}
	for _, id := range []uint32{36302, 36300, 24308, 36301, 24304} {
		if _, ok := at[id]; !ok {
			t.Fatalf("the winner got no %d: %v", id, order)
		}
	}
	if !(at[36302] < at[36300] && at[36300] < at[24308] && at[24308] < at[36301] && at[36301] < at[24304]) {
		t.Fatalf("the winner's messages came as %v; want 36302, 36300, 24308, 36301, then 24304", order)
	}
	result := jamcodec.MessageAt(find(t, got, 36301), "+0x78")
	record := jamcodec.MessageAt(result, "+0x30")
	if jamcodec.BoolAt(result, "+0x76") || jamcodec.IntAt(record, "+0x8") != 0 || jamcodec.IntAt(record, "+0xC") != 0 ||
		jamcodec.IntAt(result, "+0x70") != int64(pointsBefore) {
		t.Fatalf("the winner's placement result: %v", result)
	}
	if want := max(pointsBefore, min(content.MaxPoints, pointsBefore+content.PointsWin)); pa.CompPoints != want {
		t.Fatalf("the winner has %d competitive points, want %d", pa.CompPoints, want)
	}
	if len(pa.Placements["open"]) != 1 || pa.Placements["open"][0] != content.PlacementWin ||
		len(pb.Placements["open"]) != 1 || pb.Placements["open"][0] != content.PlacementLoss {
		t.Fatalf("placements: winner %v, loser %v", pa.Placements["open"], pb.Placements["open"])
	}
	if pa.Skill["open"].Mu <= pb.Skill["open"].Mu || pa.Skill["open"].Games != 1 {
		t.Fatalf("hidden ratings: winner %+v, loser %+v", pa.Skill["open"], pb.Skill["open"])
	}
	card := jamcodec.MessageAt(find(t, got, 36302), "+0x78")
	if pins := len(jamcodec.ListAt(card, "+0x0")); pins == 0 {
		t.Fatalf("the card has no ratings: %v", card)
	}

	// two placed players: the next match moves the visible rating
	c, d := f.login("Charlie"), f.login("Delta")
	s.LockState()
	for _, p := range []*player{c, d} {
		p.account.Profile.Ratings["open"], p.account.Profile.Matches["open"] = 2500, need
	}
	s.UnlockState()
	match = queueApart(f, open, c, d)
	c.Flush()
	s.LockState()
	handlers.GameResult(s, gamehost.Result{Account: c.account.ID, Match: match, Outcome: int(accounts.Win), Played: 600,
		Ranked: true, Card: open}, s.Now())
	s.UnlockState()
	got = c.Collect(500 * time.Millisecond)
	record = jamcodec.MessageAt(jamcodec.MessageAt(find(t, got, 36301), "+0x78"), "+0x30")
	before, after := jamcodec.IntAt(record, "+0x8"), jamcodec.IntAt(record, "+0xC")
	if before != 2500 || after <= 2500 || after > 2560 || jamcodec.IntAt(record, "+0x22") != 3 {
		t.Fatalf("a placed win: SR %d to %d, tier %d", before, after, jamcodec.IntAt(record, "+0x22"))
	}
	t.Logf("a placed win against an even team: %d to %d", before, after)
}
