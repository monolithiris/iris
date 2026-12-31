// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
)

// The messages that tell a mode's graph from outside its rules how its match ends. DATA: the Workshop's action graphs send the
// first two to the mode entity (0x1384 Declare Team Victory, 0x1D55 Declare Match Draw with team -1, 0x1ABB Declare Player
// Victory), and a mission's flow sends the third (0xD28 n121, 0x100B n95 and 0x197B n73 take it).
const (
	teamWinsMessage    = 0x02400000000009A3
	teamWinsTeam       = 0x8D
	playerWinsMessage  = 0x0240000000000D01
	playerWinsPlayer   = 0x498
	missionOverMessage = 0x024000000000071B
	missionOverWon     = 0x3AE
	// lastStageMessage sets the last stage of a graph at once and names no winner.
	lastStageMessage = 0x024000000000070E
)

// lastStageWinner is the variable the last stage names the winner from, for the graphs that take no teamWinsMessage: Mei's Snowball
// Offensive (0xCE4 n32), Yeti Hunter (0x112A n196) and Freezethaw Elimination (0x1A59 n356). Lucioball has none: its last stage
// compares the scores (0xF9D n23).
var lastStageWinner = map[int]expr.VarRef{
	0xCE4:  {Scope: expr.InstanceScope, ID: 7525},
	0x112A: {Scope: expr.EntityScope, ID: 7525},
	0x1A59: {Scope: expr.InstanceScope, ID: 13155},
}

// The last stage of Junkenstein's Revenge (0xC8C n20) has the players win when either is set: the final wave fell, or Endless was
// held long enough.
var (
	junkensteinWon  = expr.VarRef{Scope: expr.InstanceScope, ID: 8617}
	junkensteinHeld = expr.VarRef{Scope: expr.InstanceScope, ID: 11776}
)

// EndGame implements server.GameEnder: the mode's graph is told the winner, whatever the score is, and plays the end as after a
// played match.
func (m *Match) EndGame(sp server.Player, end gamehost.GameEnd) error {
	p := m.playerOf(sp)
	r := m.modePlay.mode
	switch {
	case p == nil || p.gone || p.bot != nil:
		return gamehost.ErrNotPlaying
	case m.over():
		return gamehost.ErrMatchEnded
	case r == nil || !m.HasResult():
		return gamehost.ErrNoGameEnd
	case p.spectator() && end != gamehost.GameDraw:
		return gamehost.ErrNoTeam
	}
	won := end == gamehost.GameVictory
	winner := nodes.NoWinner
	switch end {
	case gamehost.GameVictory:
		winner = p.team
	case gamehost.GameDefeat:
		winner = 1 - p.team
	}
	message := uint64(teamWinsMessage)
	params := map[int]expr.Value{teamWinsTeam: winner}
	vars := map[expr.VarRef]expr.Value{}
	last, byLastStage := lastStageWinner[r.Graph]
	switch {
	case m.maps.FreeForAll && !won:
		return gamehost.ErrOnlyVictory
	case m.maps.FreeForAll:
		message, params = playerWinsMessage, map[int]expr.Value{playerWinsPlayer: expr.Entity{ID: p.entity}}
	case (m.waves != nil || m.junkensteinMode()) && end == gamehost.GameDraw:
		return gamehost.ErrNoDraw
	case m.waves != nil:
		message, params = missionOverMessage, map[int]expr.Value{missionOverWon: won}
	case m.junkensteinMode():
		message, vars[junkensteinWon], vars[junkensteinHeld] = lastStageMessage, won, won
	case byLastStage:
		message, vars[last] = lastStageMessage, winner
	}
	taken := 0
	m.inMode("the order to end the match", func() {
		for ref, value := range vars {
			r.Inst.Write(ref, true, value)
		}
		taken = r.Receive(message, &runtime.Params{ByID: params}, 0)
		if message == lastStageMessage { // again: a stage that is left may set its own next one over the last (0xCE4 n86)
			r.Receive(message, &runtime.Params{}, 0)
		}
		if m.maps.FreeForAll && m.assembling() { // 0xF73 n343 takes the winner once the match plays
			r.SetSeconds(1)
		}
	})
	if taken == 0 {
		return gamehost.ErrNoGameEnd
	}
	if m.pause.on {
		m.pause.resumeAt.Set(m.pause.wall) // as EndMatch
	}
	m.logf("%s ended the match by a command: %s", p.Describe(), end)
	return nil
}
