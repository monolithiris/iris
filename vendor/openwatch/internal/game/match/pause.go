// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"time"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/server"
	"openwatch/internal/jamcodec"
)

// pauseClock is a custom game's pause (Pause Match): whether the match is paused, and how much of the server's time and
// ticks it was paused for. The match's time leaves the time out and the mode graph's frames the ticks (Update): its
// timers, the mode graph's stages and the respawns go on from where they stood.
type pauseClock struct {
	on        bool
	since     float64 // the server's time and tick when the pause began
	sinceTick int
	seconds   float64 // the time and the ticks of the pauses that ended
	ticks     int
	wall      float64 // the server's time and tick at the last Update
	wallTick  int
	// resumeAt is when a pause that is ending ends (resumeSeconds after the owner asked); unset while it holds.
	resumeAt optional[float64]
}

// resumeSeconds is the countdown before a paused match goes on (seen in game: three seconds); the games show it from
// 20311 (Match.Pause).
const resumeSeconds float32 = 3

// pauseScale and runScale are the rates of 20307 (messages.TimeScaleID): the client sets the clock of its game to it
// , and its input and play stop while
// it is 0.
const (
	pauseScale float32 = 0
	runScale   float32 = 1
)

// Pause implements server.Pauser: the owner of a custom game pauses its match (21619 with true, the in-match menu's
// Pause Match, seen in game) and resumes it (21619 with false, or with true while it is paused). The games are told the
// rate of their clock (20307): 0 stops them. A resume counts resumeSeconds down first: the games are told when it ends
// (20311 {seconds}, which the client makes a deadline on its game clock, and its HUD shows, bit
// 0x100), the match stays paused until then (stepPause) and the games are told the rate 1 at its end, which clears the
// deadline. A Pause Match during the countdown keeps the match paused (20307 with 0 clears the deadline). A request from
// another player, or in another match, is refused.
func (m *Match) Pause(sp server.Player, on bool) {
	p := m.playerOf(sp)
	if p != nil {
		m.record(map[string]any{"t": "pause", "p": p.name, "k": m.tick, "on": on})
	}
	if p == nil || !m.custom.On || (p.account != m.custom.Owner && m.ownerPlays()) {
		m.logf("a pause request from a player who may not pause the match: refused")
		return
	}
	switch {
	case !m.pause.on && on:
		m.beginPause()
		m.logf("%s paused the match", p.name)
	case m.pause.on && m.pause.resumeAt.IsSet() && on:
		m.pause.resumeAt.Clear()
		m.sendTimeScale(pauseScale)
		m.logf("%s kept the match paused", p.name)
	case m.pause.on && !m.pause.resumeAt.IsSet():
		m.pause.resumeAt.Set(m.pause.wall + float64(resumeSeconds))
		m.sendToGames(messages.ResumeID, jamcodec.Message{"+0x78": resumeSeconds})
		m.logf("%s resumes the match in %.0f s", p.name, resumeSeconds)
	}
}

// stepPause ends a pause whose countdown is over (Pause); it reports whether the match is still paused.
func (m *Match) stepPause(now float64, tick int) bool {
	if !m.pause.on {
		return false
	}
	if !m.pause.resumeAt.IsSet() || now < m.pause.resumeAt.Get() {
		return true
	}
	m.pause.on = false
	m.pause.resumeAt.Clear()
	m.pause.seconds += now - m.pause.since
	m.pause.ticks += tick - m.pause.sinceTick
	m.sendTimeScale(runScale)
	m.logf("the match goes on")
	return false
}

// beginPause pauses the match: the games are told to stop their clock.
func (m *Match) beginPause() {
	m.pause.on = true
	m.pause.since, m.pause.sinceTick = m.pause.wall, m.pause.wallTick
	m.pause.resumeAt.Clear()
	m.sendTimeScale(pauseScale)
}

// ownerPlays reports whether the custom game's owner is in the match; while not, any player of it may pause it and
// resume it, so that a match its owner's dropped game paused can go on.
func (m *Match) ownerPlays() bool {
	for _, p := range m.players {
		if p.account == m.custom.Owner && !p.gone && p.bot == nil {
			return true
		}
	}
	return false
}

// Disconnected implements server.Disconnecter: with the custom game's lobby setting Pause Game on Player Disconnect, a
// player whose game drops pauses the match (the owner, or anyone while the owner is not in it, resumes it). A match that
// is over, or paused already, stays as it is.
func (m *Match) Disconnected(sp server.Player) {
	p := m.playerOf(sp)
	if p != nil {
		m.record(map[string]any{"t": "dropped", "p": p.name, "k": m.tick})
		p.dropped = true // its leave follows: a drop the lobby offers Rejoin Match for files no result until it is final (finalDrops)
		p.dropAt.Set(m.now)
	}
	if p == nil || !m.custom.On || !m.custom.PauseOnDisconnect || m.pause.on || m.over() {
		return
	}
	m.beginPause()
	m.logf("%s's game dropped: the match is paused", p.name)
}

// Paused implements server.Pauser.
func (m *Match) Paused() bool { return m.pause.on }

// sendTimeScale tells every connected game of the match the rate of its clock (20307).
func (m *Match) sendTimeScale(scale float32) {
	m.sendToGames(messages.TimeScaleID, jamcodec.Message{"+0x78": scale})
}

// sendToGames sends a message to every connected game of the match that has its own entity.
func (m *Match) sendToGames(id uint32, value jamcodec.Message) {
	for _, p := range m.players {
		if p.out != nil && p.stepsDone > 0 {
			p.out.QueueReliable(id, jamcodec.Clone(value).(jamcodec.Message))
		}
	}
}

// MinimumLatency implements server.LatencyFloor: the custom game's Minimum Latency (main's pause.go).
func (m *Match) MinimumLatency() time.Duration { return m.custom.MinimumLatency }

var (
	_ server.Pauser       = (*Match)(nil)
	_ server.Disconnecter = (*Match)(nil)
	_ server.LatencyFloor = (*Match)(nil)
)
