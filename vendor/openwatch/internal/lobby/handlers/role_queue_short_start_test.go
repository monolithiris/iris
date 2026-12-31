// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
)

// Catches: a role queue match that starts with fewer players dropping its role slots, so every All Roles player gets
// tank (#239). Two players to start, all six search as All Roles (the client sends tank, damage, support): the two who
// start are one tank per team, and the four who join the running match take damage and support, never a second tank
// while a role is still empty.
func TestARoleQueueMatchStartedShortKeepsItsRoles(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	allRoles := []any{uint64(2), uint64(1), uint64(3)}
	search := func(p *player) {
		p.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
		p.Expect(jamgroups.QueueWaits, 56200)
		p.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": allRoles})
	}
	first := f.login("Alpha")
	search(first)
	search(f.login("Bravo"))
	first.Expect(jamgroups.Queue, 44202)
	match := matchOf(f, first)
	for _, name := range []string{"Charlie", "Delta", "Echo", "Foxtrot"} {
		p := f.login(name)
		search(p)
		p.Expect(jamgroups.Queue, 44202)
		if matchOf(f, p) != match {
			t.Fatalf("%s did not join the running match", name)
		}
	}
	lineup, err := f.h.Game.Lineup(context.Background(), match)
	if err != nil {
		t.Fatal(err)
	}
	teams := [2]map[int]int{{}, {}}
	for _, e := range lineup {
		teams[e.Team][e.Role]++
	}
	want := map[int]int{2: 1, 1: 1, 3: 1}
	for i, roles := range teams {
		if len(roles) != len(want) || roles[1] != 1 || roles[2] != 1 || roles[3] != 1 {
			t.Errorf("team %d plays %v (role: players), want one tank, one damage and one support %v", i, roles, want)
		}
	}
}
