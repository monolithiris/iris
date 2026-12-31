// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math/rand"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
)

// Sides and teams. Which team attacks is no matter of its number: the mode's graph writes the attacking team to variable
// 0x2A2B of its entity (0xF4A n92, 1 at the start; Skirmish's 0xD76 as well) and the defending one to 0x2A2C
// (DefendingTeam, 0xF4A n131). The clients get both, and HUD 0x1FEB chooses its ATTACK or DEFEND by 0x2A2B against the
// local team (the C++ server's Escort notes). A swap between rounds changes these variables and no player's team. A mode
// that names neither has no sides: Control (0xEC2 has it as a message's parameter only), deathmatch and the Practice Range.
//
// A change of team (changeTeam; .team1 and .team2 came with PR #36) acts at once. What is sent:
//   - the filter word (component 26, which GetTeam and IsEnemy read), to everyone who has the entity;
//   - the word of every training bot to the player's client, as its ally bit is the viewer's own (sendBotFilters);
//   - the boards;
//   - message struct 20301, to every client of the match. The client replaces its copy (0x7d90f0, into 0x587e10) and sends
//     message 0x741, so it works in mid-match. HYPOTHESIS: hero select and Tab follow it; refuted by either showing the old
//     team in live play.
//
// A living body goes back to the new team's room by the game's own order 0x5D1, which Control sends to everyone when the
// round changes (0xEC2 n134) and the spawn manager too (0xC8F n14): the body's graph asks by 0x685, the manager answers for
// the team of the asker by 0x687, and Respawn acts. A dead one asks for its new team in the same way. The living hero of a
// player whose controller no graph runs is made again at the new team's spawn.

const (
	attackingTeamVar = 0x2A2B
	defendingTeamVar = 0x2A2C
)

var _ server.SideChooser = (*Match)(nil)

// sideTeam is the team that has a side now; false while the mode names none.
func (m *Match) sideTeam(side gamehost.Side) (int, bool) {
	r := m.modePlay.mode
	if !m.modeFromGraph() || m.maps.FreeForAll || r.Comp == nil {
		return 0, false
	}
	team := func(id int) (int, bool) {
		v := r.Comp.EntityVar(id, false)
		if v == nil || v.Value() == nil {
			return 0, false
		}
		n := expr.ToInt(v.Value(), -1)
		return n, n == 0 || n == 1
	}
	attacking, ok := team(attackingTeamVar)
	if !ok {
		return 0, false
	}
	if side == gamehost.SideAttack {
		return attacking, true
	}
	if defending, ok := team(defendingTeamVar); ok && defending != attacking {
		return defending, true
	}
	return 1 - attacking, true
}

// ChooseSide implements server.SideChooser: the player goes to the team that has the side now. A side asked for before the
// graph has started (at the first entry into the world) is kept until the mode names its sides (applySides).
func (m *Match) ChooseSide(sp server.Player, side gamehost.Side) (gamehost.SideChoice, error) {
	var none gamehost.SideChoice
	p := m.playerOf(sp)
	if p == nil || p.gone || p.bot != nil {
		return none, gamehost.ErrNotPlaying
	}
	team, named := p.team, true
	if side != gamehost.SideNone {
		team, named = m.sideTeam(side)
	}
	if !named {
		if m.assembleEnds.IsSet() || !m.modeFromGraph() {
			return none, gamehost.ErrNoSides
		}
		p.side = side
		return gamehost.SideChoice{Team: p.team + 1, Pending: true}, nil
	}
	p.side = gamehost.SideNone
	moves := team != p.team
	if moves {
		if err := m.changeTeam(p, team); err != nil {
			return none, err
		}
	}
	return gamehost.SideChoice{Team: team + 1, Moved: moves}, nil
}

// drawAISides draws, once, which side the players of a Play vs AI match take, on the first tick the mode names its sides. The
// card gives the AI a team (team 1 on the three Play vs AI cards: card 0x0630000000000070-72's m_teamLimits), the attack modes'
// graph names team 1 the attacker at its start (0xF4A n103) and, with no Competitive Rules (0x2548) in the cards' rulesets,
// plays one round with no side swap: kept as it is, the players defend in every Assault, Escort and Hybrid match. Retail's
// players met the AI on both sides (bots stuck in spawn "when bots are on attack" on some maps and "on defense" on others,
// Blizzard forum, 2019), so half the matches the players' team is named the attacker instead, in the tick the graph names it,
// before a client is sent the variables. A mode that names no sides (Control) is left alone.
func (m *Match) drawAISides() {
	if m.aiSides || len(m.maps.AI) == 0 || m.maps.FreeForAll {
		return
	}
	attack, ok := m.sideTeam(gamehost.SideAttack)
	if !ok {
		m.aiSides = m.assembled // the mode no longer will
		return
	}
	m.aiSides = true
	players := 1 - attack
	if !m.isAITeam(attack) || m.isAITeam(players) || rand.New(rand.NewSource(int64(m.seed)^0x5EED51DE)).Intn(2) == 0 {
		return
	}
	r := m.modePlay.mode
	r.Comp.Set(attackingTeamVar, teamValueLike(r.Comp.EntityVar(attackingTeamVar, false).Value(), players))
	r.Comp.Set(defendingTeamVar, teamValueLike(r.Comp.EntityVar(attackingTeamVar, false).Value(), attack))
	m.logf("Play vs AI: the players' team %d attacks, the AI's team %d defends", players+1, attack+1)
}

// teamValueLike is team in the number type the graph wrote the side's variable with.
func teamValueLike(was expr.Value, team int) expr.Value {
	switch was.(type) {
	case float64:
		return float64(team)
	case float32:
		return float32(team)
	case int64:
		return int64(team)
	}
	return team
}

// applySides moves the players in the world who asked for a side (the account's choice, gamehost.PlayerSpec.Side, or an
// early ChooseSide) to the team that has it, as soon as the mode names its sides. That happens once: the swaps between
// rounds are the game's. A player stays when the team is full.
func (m *Match) applySides() {
	m.drawAISides() // first: a side asked for is judged against the drawn sides
	for _, p := range m.players {
		if p.side == gamehost.SideNone || p.gone || p.bot != nil || !p.spawned {
			continue
		}
		team, ok := m.sideTeam(p.side)
		if !ok {
			if !m.modeFromGraph() || m.maps.FreeForAll || m.assembled {
				p.side = gamehost.SideNone // no sides will come
			}
			continue
		}
		side := p.side
		p.side = gamehost.SideNone
		if p.team == team {
			continue
		}
		if err := m.changeTeam(p, team); err != nil {
			m.logf("%s asked for the side %v and cannot go to team %d: %v", p.Describe(), side, team+1, err)
		}
	}
}

// ChangeTeam implements server.TeamChanger: the lobby's .team1 and .team2 (gamehost.GameHost's ChangeTeam) put the player on
// team 0 or 1 of the match, as changeTeam does for a side's choice. After Bogu's ChangeTeam of the team commands (PR #36,
// commit d7843f0).
func (m *Match) ChangeTeam(sp server.Player, team int) error {
	p := m.playerOf(sp)
	if p != nil {
		m.record(map[string]any{"t": "team", "p": p.name, "k": m.tick, "team": team})
	}
	return m.changeTeam(p, team)
}

// changeTeam puts the player on team 0 or 1 of the match, with the body brought back in the new team's spawn room, the
// controller's filter word, the training bots' words on the player's client (the first point of Logo2K's review of #36) and
// the game struct. A free-for-all has no teams, and no move goes to or from the spectators (gamehost.ErrNoTeam): a live one
// left the client watching a camera it could not leave, or with no hero to pick (game check 2026-11-22), so a custom game
// room joins the player to its match again in its new seat (handlers' rejoinRoomMatch). A full team takes nobody
// (gamehost.ErrTeamFull), and neither does a team the queue card gives to the AI: a side asked for in Play vs AI that the mode
// names for the AI's team leaves the player where it is.
func (m *Match) changeTeam(p *Player, team int) error {
	switch {
	case p == nil || p.bot != nil || p.gone:
		return gamehost.ErrNotPlaying
	case m.maps.FreeForAll || team != 0 && team != 1 || p.spectator():
		return gamehost.ErrNoTeam
	case p.team == team:
		return nil
	case m.isAITeam(team) || m.teamPlayers(team, p) >= m.maps.TeamSizes[team]:
		return gamehost.ErrTeamFull // a team the card gives to the AI has no player seat (matchmaker.QueueRules.HumanSizes)
	}
	if m.hasTeamParticipantSlots() {
		p.teamSlot = m.nextTeamParticipantSlot(team)
	}
	p.team = team
	m.teamSet(p) // the lobby's team chat and voice follow (gamehost.TeamChanged)
	p.spawn = m.teamSpawn(p)
	if p.controller != nil {
		p.controller.World.Filter = playerFilter | p.teamBit()
	}
	m.sendFilter(p)
	m.sendBotFilters(p)
	for _, o := range m.players {
		// a held message's team filter (the role limit's 0x70B) reads the teams of its receiver and senders: no source changed
		if o.controller != nil {
			o.controller.Comp.RetestHeld()
		}
		if o.bodyScript != nil {
			o.bodyScript.Comp.RetestHeld()
		}
	}
	for _, viewer := range m.players {
		viewer.statsSent, viewer.nextStats = nil, 0 // the board's medals count among the teammates
		if viewer.out != nil && viewer.stepsDone >= 2 {
			viewer.out.QueueReliable(messages.GameStructID, m.gameStructMessage(viewer))
		}
	}
	switch {
	case !p.hasBody:
		p.mover = p.newMover()
	case m.combat.IsDead(p):
		// the respawn finds the new team's place, by its request or from p.spawn
	case p.RespawnFromGraph():
		m.deliver(p.body, guidname.MessageComeBack, nil, GameModeEntity)
	default:
		at := p.spawn
		m.switchHeroAt(p, p.hero, &at)
	}
	m.logf("%s changed team", p.Describe())
	return nil
}

// teamPlayers is how many players the team has besides p, without the hero bots and those who left.
func (m *Match) teamPlayers(team int, p *Player) int {
	n := 0
	for _, q := range m.players {
		if q != p && !q.gone && q.bot == nil && q.team == team {
			n++
		}
	}
	return n
}

// teamSpawn is the spawn point a player who changes team takes: the new team's wait point (waitPoint).
func (m *Match) teamSpawn(p *Player) spawnPoint {
	at, _ := m.waitPoint(p.team)
	return at
}

// sendFilter sends the player entity's filter bits (component 26, as playerCreate sets them) to its own client and to
// every client that has the entity.
func (m *Match) sendFilter(p *Player) {
	filter := uint64(playerFilter) | p.teamBit()
	components := world.Components{{Index: 26, Values: []any{filter}}}
	if m.hasTeamParticipantSlots() {
		components = append(components, world.Component{Index: 74, Values: m.participant(p)})
	}
	for _, viewer := range m.players {
		_, shown := viewer.shown[p.entity]
		if viewer.out == nil || !viewer.spawned || viewer != p && !shown {
			continue
		}
		update := world.NewEntityUpdate(p.entity)
		update.Op = world.OpUpdate
		update.Build = func(origin int) (*world.Record, error) {
			return world.Update(origin, components)
		}
		viewer.Queue(update)
	}
}

// sendBotFilters sends the player's client the word of every living training bot for the player's team of now. The word is
// the viewer's own (the ally bit is on for the bots of his team) and goes in the bot's create alone otherwise, while the
// server goes by the new team at once (obstaclesFor, filterFacts). Without this the client kept its old allies after a
// change, and the client's and the server's mover came up to 8.9 m apart beside a bot of the Range (Logo2K's review of
// #36). No one else's words change with the player's team. A dead bot has the new word in its next create
// (combat.respawnBot).
func (m *Match) sendBotFilters(p *Player) {
	if _, shown := m.botsShown[p.slot]; !shown || p.out == nil {
		return // the creates still to come have the new word
	}
	for _, b := range m.bots {
		if b.Dead {
			continue
		}
		filter := m.botFilter(p, b)
		update := world.NewEntityUpdate(b.Entity)
		update.Op = world.OpUpdate
		update.Build = func(origin int) (*world.Record, error) {
			return world.Update(origin, world.Components{{Index: 26, Values: []any{filter}}})
		}
		p.Queue(update)
	}
}
