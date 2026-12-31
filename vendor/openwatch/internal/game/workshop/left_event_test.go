// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"testing"
)

type leftMatch struct {
	MatchState
	players map[uint32]struct {
		team, hero uint64
		slot       int
	}
}

func (m leftMatch) OnTeam(id uint32, team uint64) bool { return m.players[id].team == team }
func (m leftMatch) Hero(id uint32) uint64              { return m.players[id].hero }
func (m leftMatch) Slot(id uint32) int                 { return m.players[id].slot }

func TestPlayerLeftMatchUsesTheDepartedPlayersEventFilters(t *testing.T) {
	const left = 10
	m := leftMatch{players: map[uint32]struct {
		team, hero uint64
		slot       int
	}{1: {2, 3, 4}, 2: {5, 6, 7}}}
	x := &Executor{
		Match: m, EventNames: map[string]int{"Player Left Match": left},
		Rules: []Rule{
			{Name: "departed team and hero", Event: left, Team: 2, Hero: 3},
			{Name: "departed team and slot", Event: left, Team: 2, Slot: 5},
			{Name: "remaining player", Event: left, Team: 5, Hero: 6},
		},
		threads: map[threadKey]*thread{},
	}
	p1 := Player{Entity: 1}
	p2 := Player{Entity: 2}
	x.Tick(0, []Player{p1, p2})
	delete(m.players, 1)
	x.Tick(1, []Player{p2})
	if x.Fired != 2 {
		t.Errorf("fired %d rules, want 2 for the departed player's team, hero and slot", x.Fired)
	}
}
