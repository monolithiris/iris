// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"

	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
)

// A custom game room's AI players (the room's Add AI and Remove AI, gamehost.MapSpec.CustomAI at Start and
// server.AIRoster's SetAI while the match plays): each is a hero bot of the match, on the team the room seats it on, that runs
// its hero's AI as a Play vs AI filler does (heroBot.fill: herobrain.go's AI controller, botdrive.go's walk). The room's id of
// the player stays on the bot (heroBot.customAI), so a SetAI that drops it takes that bot away and one that moves it to the
// other team or gives it another hero makes it again there.
//
// The difficulty is the room's (24003 +0xC, 1 to 3) and is kept on the bot (heroBot.level) as a card's level is; no asset of
// the install reads a Versus AI level for a bot's behaviour (fill.go, gap-sv3), so what it changes is the server's own design,
// botskill.go (INFERRED: the room's difficulty is the card level's counterpart).

var _ server.AIRoster = (*Match)(nil)

// SetAI implements server.AIRoster: the room's AI players are now ai.
func (m *Match) SetAI(ai []gamehost.AISpec) {
	if !m.custom.On {
		return
	}
	rows := make([]map[string]any, len(ai))
	for i, a := range ai {
		rows[i] = map[string]any{"id": "0x" + hex(a.ID), "hero": "0x" + hex(a.Hero), "team": a.Team, "difficulty": a.Difficulty}
	}
	m.record(map[string]any{"t": "ai", "k": m.tick, "ai": rows})
	m.custom.AI = slices.Clone(ai)
	m.customAIDue = true
	m.syncCustomAI()
}

// syncCustomAI makes the match's room AI bots the room's AI players: a bot the room no longer has (or has on another team, or
// as another hero) goes, and each one the match has no bot of yet is made on a candidate point of its team. As the fill does
// (fillSeats), the new ones wait for a player in the match and for the mode's spawn tags; a removal needs neither.
func (m *Match) syncCustomAI() {
	if !m.customAIDue {
		return
	}
	want := map[uint64]gamehost.AISpec{}
	for _, a := range m.custom.AI {
		if a.Team == 0 || a.Team == 1 {
			want[a.ID] = a
		}
	}
	perTeam := [2]int{}
	var occupiedFFA map[[3]float64]bool
	if m.maps.FreeForAll {
		occupiedFFA = make(map[[3]float64]bool)
	}
	for _, b := range m.heroBots() {
		if b.bot.customAI == 0 {
			continue
		}
		if a, keep := want[b.bot.customAI]; keep && a.Team == b.team && a.Hero == b.hero.GUID {
			b.bot.level = a.Difficulty
			delete(want, a.ID)
			perTeam[b.team]++
			if occupiedFFA != nil {
				occupiedFFA[b.spawn.position] = true
			}
			continue
		}
		m.removeBot(b)
	}
	if len(want) == 0 {
		m.customAIDue = false
		return
	}
	present := slices.ContainsFunc(m.players, func(p *Player) bool { return !p.gone && p.bot == nil })
	if !present || !m.tagsWritten() {
		return
	}
	m.customAIDue = false
	for _, a := range m.custom.AI { // in the room's order
		if _, add := want[a.ID]; !add {
			continue
		}
		hero, ok := m.deps.Heroes.Get(a.Hero)
		if !ok {
			m.warnf("the room's AI player %X plays hero %X, which the game data has not", a.ID, a.Hero)
			continue
		}
		points := m.candidatePoints(a.Team)
		if len(points) == 0 {
			m.warnf("no spawn point for the team %d's AI player %X", a.Team+1, a.ID)
			continue
		}
		slot, free := m.botSlot()
		if !free {
			m.warnf("no slot is free for the room's AI player %X", a.ID)
			return
		}
		at := points[perTeam[a.Team]%len(points)] // one point each while there are points
		if occupiedFFA != nil {
			// Both lobby teams share the FFA spawn points.
			if i := slices.IndexFunc(points, func(p spawnPoint) bool { return !occupiedFFA[p.position] }); i >= 0 {
				at = points[i]
			}
			occupiedFFA[at.position] = true
		}
		perTeam[a.Team]++
		m.addBot(nil, hero, at.position, wrapYaw(int(math.Round(at.yaw*65536/360))), slot, a.Team, heroBot{fill: true, level: a.Difficulty, customAI: a.ID})
		m.logf("the room's AI player %X joins team %d as %s (difficulty %d)", a.ID, a.Team+1, hero.Name, a.Difficulty)
	}
}
