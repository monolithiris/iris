// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
)

var _ server.Achiever = (*Match)(nil)

// The achievements a queue match (one with a queue card; not a custom game) reports to the lobby as they are met: an
// achievement's statescript criterion, as soon as a graph's Criteria action names it for a player (gamehost.Progress, taken
// by the server through server.Achiever). The heroes' and the modes' graphs count the feat themselves (121 of the 130 such
// criteria are in the graphs the server runs) and the Criteria action's targets are the player's body, own entity or made
// entity. What the match's numbers earn (a stat of one game, the career's counts) the lobby judges from the player's
// gamehost.Result, which carries them already.
//
// Custom games, the Practice Range and the Tutorial report no achievement criteria. A queue match reports every criterion with its card, and
// the lobby counts an achievement limited to Quick Play and competitive (its description's "in Quick or Competitive Play",
// catalog.Achievement.Modes) only for those cards: the criteria hold no such condition, the graphs fire anywhere.

// noteCriterion reports a graph's criterion that meets an achievement, for the player its speaker is.
func (m *Match) noteCriterion(s nodes.Speech) {
	if s.Criterion == 0 || m.card == 0 || m.custom.On || !m.deps.Achievements.IsCriterion(s.Criterion) {
		return
	}
	p := m.achiever(s.Speaker)
	if p == nil {
		m.logf("achievement criterion %s from %08X: no player stands for that entity, dropped", hex(s.Criterion), s.Speaker)
		return
	}
	// A graph that keeps a feat on (the payload's 0x1225 n92 every second past 60 s) asks it again; the lobby takes it once,
	// so the match tells it once per player.
	key := [2]uint64{p.account, s.Criterion}
	if m.criteriaSent[key] {
		return
	}
	if m.criteriaSent == nil {
		m.criteriaSent = map[[2]uint64]bool{}
	}
	m.criteriaSent[key] = true
	m.logf("%s met achievement criterion %s", p.name, hex(s.Criterion))
	m.progress = append(m.progress, gamehost.Progress{Account: p.account, Match: m.id, Criteria: []uint64{s.Criterion},
		Card: m.card, Ranked: m.Ranked(), VersusAI: len(m.maps.AI) > 0})
}

// achiever is the player a criterion's speaker stands for: the player whose body or own entity it is, or whose made entity it
// is (its master, as a TrackStat's stat is: trackStat); nil for a bot, a player with no account or no player.
func (m *Match) achiever(entity uint32) *Player {
	if m.made != nil {
		if e := m.made.Get(entity); e != nil && e.Master != 0 {
			entity = e.Master
		}
	}
	p := m.playerByEntity(entity)
	if p == nil || p.bot != nil || p.account == 0 {
		return nil
	}
	return p
}

// TakeProgress implements server.Achiever: the criteria met since the last call, once; none of a cancelled match.
func (m *Match) TakeProgress() []gamehost.Progress {
	if m.cancelled {
		return nil
	}
	out := m.progress
	m.progress = nil
	return out
}
