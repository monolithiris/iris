// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The deaths a mode graph counts.
//
// Team Deathmatch's score is its graph's own: 0xF60 takes message 0x884 with the team of a body that died (parameter 0x8D) and
// whether the body killed itself (0x4A0), and gives the other team a point, or takes one from the body's own team (pos 2, then
// 195 to 200); the first team at its target ends the match (pos 3 and 4), and so does the clock. In the game it is the body that
// sends the message: the mode's body script 0x1066 runs on every hero and answers the body's "died" (0x3E) with it (pos 17 to
// 20: 0x4A0 is true when the death names no killer or the body itself). The server's bodies do not run a mode's body script, so
// the match sends 0x884 for the body, with both parameters as the script would fill them. Any mode graph that runs is given
// it, since only one that counts such deaths has an entry for it. A player whose body does run the mode's body script
// (modeBodyGraph, spawnflow.go) sends it from there, and the match sends none.
//
// teamDeathTeam and teamDeathSelf are the parameters of the message, guidname.MessageTeamDeath.
const (
	teamDeathTeam = 0x8D
	teamDeathSelf = 0x4A0
)

// Deathmatch (free-for-all) takes 0x81D for a kill with the killer's body (0x39E) and the victim's (0x498), and 0x872 for
// a suicide, with the victim's body as 0x498. They too go to whichever mode graph runs: no other mode's takes them.
const (
	dmKiller = 0x39E
	dmVictim = 0x498
)

var _ combat.DeathWatcher = arena{}

// PlayerDied implements combat.DeathWatcher: Team Deathmatch's and Deathmatch's graphs are told of the death as the body's
// script would tell it.
func (a arena) PlayerDied(killer, victim combat.Combatant) {
	m := a.m
	p, ok := victim.(*Player)
	if ok && m.downs(p) {
		p.Stats().Add(guidname.StatIncapacitations, 1) // 0xF45 n126, the slice of 0xF45 the server does not run
	}
	if !ok || m.modePlay.mode == nil {
		return
	}
	// The script of this body reports the death itself.
	if p.modeBody {
		return
	}
	params := &runtime.Params{ByID: map[int]expr.Value{teamDeathTeam: p.team, teamDeathSelf: killer.Slot() == victim.Slot()}}
	r := m.modePlay.mode
	if !m.inMode("a message to it", func() { r.Receive(guidname.MessageTeamDeath, params, p.body) }) {
		return
	}
	switch k, isPlayer := killer.(*Player); {
	case !isPlayer || killer.Slot() == victim.Slot():
		params := &runtime.Params{ByID: map[int]expr.Value{dmVictim: p.body}}
		m.inMode("a message to it", func() { r.Receive(guidname.MessageDeathmatchSuicide, params, p.body) })
	default:
		params := &runtime.Params{ByID: map[int]expr.Value{dmKiller: k.body, dmVictim: p.body}}
		m.inMode("a message to it", func() { r.Receive(guidname.MessageDeathmatchKill, params, k.body) })
	}
}
