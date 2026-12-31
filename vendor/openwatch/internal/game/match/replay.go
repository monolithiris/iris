// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"sync"
	"time"

	"openwatch/internal/game/reel"
	"openwatch/internal/gamehost"
)

// The match's whole recording, for its players' Replays tab (reel.Record, docs/DESIGN.md "Replays"): on in every match the server
// makes unless OW174_NO_REPLAYS is on or no folder is set (Deps.ReplaysDir). It reads the reels' views (reels.go), writes its
// frames from the first tick a player has a body, and ends at the game over, or when the server says the match is over for it
// (EndReplay: its players left, it was given up, the server stops). The lobby is told by gamehost.ReplaySaved once the file is
// finished, off the match's goroutine.

// ReplayMaxBytes caps a match's recording. Capture stops before the next frame would exceed it. The earlier frames are saved
// at match end. MEASURED in the 12-player fight of e2e TestPerfFight (every hero firing and swapping): about
// 4 MB a minute, uncompressed; so this holds 32 minutes of that fight, more of a normal match.
const ReplayMaxBytes = 128 << 20

// replayState is what the match keeps of its recording.
type replayState struct {
	rec *reel.Recording
	// due is the winner the game over named, for the next tick's end (endReplayAt): the game over's own tick is its last frame
	due    *int
	ended  bool
	mu     sync.Mutex
	emit   func(gamehost.Event) // where gamehost.ReplaySaved goes (ReplayTo); nil: nowhere yet
	parked *gamehost.ReplaySaved
}

// startReplay starts the match's recording when the deps let it.
func (m *Match) startReplay() {
	if m.deps.ReplaysDir == "" || m.deps.Settings.NoReplays {
		return
	}
	max := m.deps.ReplayMaxBytes
	if max == 0 {
		max = ReplayMaxBytes
	}
	o := reel.RecordOptions{
		Dir: m.deps.ReplaysDir, Name: m.recordingName(), MaxBytes: max, Owner: m.reelOwner, Own: m.reelOwnBody, Skip: m.replayCopy, Log: m.deps.Log,
	}
	if m.deps.Messages != nil {
		o.Carrier, o.Encode = m.reelCarrier, reelNotice(m.deps.Messages)
	}
	m.replay.rec = reel.Record(m.reels, reel.World{Map: m.maps.MapGUID, Mode: m.maps.ModeGUID, Quanta: 16}, o)
}

// reelCarrier is reel.RecordOptions.Carrier: the player entity and body of the player whose views viewer is, the records his
// messages go in (as a reel cut from his views carries them, cutReel).
func (m *Match) reelCarrier(viewer uint32) (entity, body uint32, ok bool) {
	for _, p := range m.players {
		if p.reelKey() == viewer && p.entity != 0 {
			if p.hasBody {
				body = p.body
			}
			return p.entity, body, true
		}
	}
	return 0, 0, false
}

// reelOwner is reel.RecordOptions.Owner: the slot of the player whose player entity or body the entity is.
func (m *Match) reelOwner(entity uint32) (uint32, bool) {
	for _, p := range m.players {
		if p.entity != 0 && entity&^0xFF == p.entity {
			return p.reelKey(), true
		}
	}
	return 0, false
}

// reelOwnBody is reel.RecordOptions.Own: the slot of the player with a game whose body the entity is (its own views hold its
// H = 0 frames, as the Play of the Game's star's do).
func (m *Match) reelOwnBody(entity uint32) (uint32, bool) {
	for _, p := range m.players {
		if p.hasBody && p.body == entity && p.HasClient() {
			return p.reelKey(), true
		}
	}
	return 0, false
}

// replayCopy is reel.RecordOptions.Skip: a viewer's copy of another player's shot when that player has reels, whose own views
// hold the copy his body's shot records name (projectiles.CopyOf, projectiles/reels.go). A bot's shot keeps its copies: the
// first viewer told gives them.
func (m *Match) replayCopy(viewer, entity uint32) bool {
	shooter, reels, ok := m.combat.Projectiles().CopyOf(int(viewer), entity)
	return ok && reels && uint32(shooter) != viewer
}

// leaveReplay lets a leaving player's views go from the recording before they are forgotten (reel.Recording.Leave).
func (m *Match) leaveReplay(p *Player) {
	if m.replay.rec != nil && !m.replay.ended {
		m.replay.rec.Leave(p.reelKey())
	}
}

// stepReplay makes the frame of the tick that ended, before the tick changes anything; at the first tick a player has a body
// the frames begin, and the tick after a game over ends the recording.
func (m *Match) stepReplay() {
	r := &m.replay
	if r.rec == nil || r.ended {
		return
	}
	if !r.rec.Begun() {
		for _, p := range m.players {
			if p.hasBody && p.spawned {
				r.rec.Begin()
				break
			}
		}
	}
	r.rec.Flush()
	if r.due != nil {
		m.endReplayAt(*r.due)
	}
}

// replayGameOver is the game over: the recording ends with the frame of this tick.
func (m *Match) replayGameOver() {
	if m.replay.rec == nil || m.replay.ended || m.replay.due != nil {
		return
	}
	winner := 0 // a game over with no team named: a draw
	if team, named := m.wonBy(); named && (team == 0 || team == 1) {
		winner = team + 1
	}
	m.replay.due = &winner
}

// discardReplay ends the recording with no file, and the lobby is not told.
func (m *Match) discardReplay() {
	if m.replay.rec != nil && !m.replay.ended {
		m.replay.ended = true
		m.replay.rec.Discard()
	}
}

// endReplayAt ends the recording: the file is finished off the tick and the lobby told (gamehost.ReplaySaved).
func (m *Match) endReplayAt(winner int) {
	r := &m.replay
	if r.rec == nil || r.ended {
		return
	}
	r.ended = true
	saved := gamehost.ReplaySaved{Match: m.id, Card: m.card, Map: m.maps.MapGUID, Mode: m.maps.ModeGUID, Winner: winner}
	for _, p := range m.players {
		if p.account == 0 && p.bot == nil {
			continue
		}
		team := 0
		if p.team == 0 || p.team == 1 {
			team = p.team + 1
		}
		saved.Players = append(saved.Players, gamehost.ReplayPlayer{Account: p.account, Name: p.name, Team: team, Hero: p.hero.GUID, Bot: p.bot != nil})
	}
	log := m.deps.Log
	r.rec.Finish(func(s reel.Saved) {
		saved.File, saved.Bytes, saved.Start, saved.Seconds, saved.Broken = s.File, s.Bytes, s.Start, s.Seconds, s.Broken != ""
		if log != nil {
			if s.Broken != "" {
				log.Warnf("[reel] the replay of match %s is broken: %s", m.recordingName(), s.Broken)
			} else {
				log.Infof("[reel] the replay of match %s is saved: %d frames, %d snapshots, %.0f s, %d KB", m.recordingName(), s.Frames, s.Keys, s.Seconds, s.Bytes>>10)
			}
		}
		r.mu.Lock()
		emit := r.emit
		if emit == nil {
			r.parked = &saved
		}
		r.mu.Unlock()
		if emit != nil {
			emit(saved)
		}
	})
}

// ReplayTo implements server.Replayer: where the finished recording is announced. A recording finished before it is told
// goes then.
func (m *Match) ReplayTo(emit func(gamehost.Event)) {
	r := &m.replay
	r.mu.Lock()
	r.emit = emit
	parked := r.parked
	r.parked = nil
	r.mu.Unlock()
	if parked != nil && emit != nil {
		emit(*parked)
	}
}

// EndReplay implements server.Replayer: the match is over for the server (its players left, it was given up, the server stops).
// A recording still running ends here with no winner, unless the game over named one; wait is how long to wait for its file.
func (m *Match) EndReplay(wait time.Duration) {
	m.inputs.sync() // the input recording's lines of the ticks that ended are in its file, as when the tick wrote them
	r := &m.replay
	if r.rec == nil {
		return
	}
	if !r.ended {
		winner := -1
		if r.due != nil {
			winner = *r.due
		}
		m.endReplayAt(winner)
	}
	if wait > 0 && !r.rec.Wait(wait) && m.deps.Log != nil {
		m.deps.Log.Warnf("[reel] the replay of match %s was not finished on disk within %.0f s", m.recordingName(), wait.Seconds())
	}
}
