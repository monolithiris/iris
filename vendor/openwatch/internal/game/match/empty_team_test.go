// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"strconv"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

func TestQuickPlayEndsWhenTheLastOpponentLeaves(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapJunkertown, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Fatal("no Junkertown Escort")
	}
	a := newBenchCard(t, game, guidname.CardQuickPlay, serverOnly(nil))
	for i := 0; i < 12; i++ {
		p := a.join(uint64(i+1), strconv.Itoa(i+1), i/6)
		a.m.MapLoaded(p, a.now)
	}
	for i := 0; i < 15*62 && modeStage(a) != stageRound; i++ {
		a.skipIdle(a.m.players[0], 1, stageSetup)
		a.step()
	}
	if modeStage(a) != stageRound {
		t.Fatalf("Escort did not start, stage %d", modeStage(a))
	}
	for _, p := range a.m.players[6:11] {
		a.m.Leave(p, "left")
	}
	if a.m.GameOver() || !slices.Equal(a.m.FreePlaces(), []int{0, 5}) {
		t.Fatalf("one opponent remains, free seats %v", a.m.FreePlaces())
	}
	last := a.m.players[11]
	a.m.Disconnected(last)
	a.m.Leave(last, "left")
	a.step()
	if !a.m.GameOver() || !a.m.Finished() || !slices.Equal(a.m.FreePlaces(), []int{0, 0}) {
		t.Fatalf("empty team, game over %v, finished %v, free seats %v", a.m.GameOver(), a.m.Finished(), a.m.FreePlaces())
	}
	for _, p := range a.m.players[:6] {
		if !p.Spared() {
			t.Errorf("%s was charged a leave", p.Name())
		}
		a.m.Leave(p, "sent home")
	}
	results := a.m.Results()
	if !a.m.Ended() || len(results) != 6 {
		t.Fatalf("ended %v, got %d results for six leavers", a.m.Ended(), len(results))
	}
	for _, r := range results {
		if !r.Left || r.Account <= 6 {
			t.Errorf("unexpected result for account %d, left %v", r.Account, r.Left)
		}
	}
}

func TestEmptyTeamCancellationExceptions(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*Match, *Player)
	}{
		{"waiting", func(m *Match, _ *Player) { m.worldSent = false }},
		{"no queue", func(m *Match, _ *Player) { m.card = 0 }},
		{"custom", func(m *Match, _ *Player) { m.custom.On = true }},
		{"free for all", func(m *Match, _ *Player) { m.maps.FreeForAll = true }},
		{"AI", func(m *Match, _ *Player) { m.maps.AI = []catalog.AITeam{{Team: 1, Level: 1}} }},
		{"ranked drop", func(_ *Match, p *Player) { p.rank, p.dropped = &gamehost.Rank{}, true }},
		{"postgame", func(m *Match, _ *Player) { m.overAt.Set(1) }},
		{"spectator", func(_ *Match, p *Player) { p.team = gamehost.SpectatorTeam }},
		{"handoff", func(m *Match, _ *Player) { m.players = append(m.players, &Player{}) }},
		{"bot", func(m *Match, _ *Player) { m.players = append(m.players, &Player{bot: &heroBot{fill: true}}) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &Match{card: guidname.CardQuickPlay, worldSent: true}
			left, other := &Player{gone: true}, &Player{team: 1}
			m.players = []*Player{left, other}
			if !m.teamEmptied(left) {
				t.Fatal("the last player on team 0 left")
			}
			tc.set(m, left)
			if m.teamEmptied(left) {
				t.Fatal("match would be cancelled")
			}
		})
	}
}
