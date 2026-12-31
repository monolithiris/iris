// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"time"

	"openwatch/internal/gamehost"
)

// Finisher is a match that its own rules can end while its players are still in it: the game mode's script declared it over.
// The game server then sends the games of its players back to the menu, and the match ends when the last of them has left, as a
// match does that its players leave by themselves. A match that is not one ends only so.
type Finisher interface {
	// Finished reports whether the match is over and its players are to go home. It stays true.
	Finished() bool
}

// Resulter is a match that reports its players' results once its rules ended it (Results drains them).
type Resulter interface {
	Results() []gamehost.Result
}

// Achiever is a match that reports the achievements' criteria its players meet (gamehost.Progress; TakeProgress drains them).
// They go to the lobby with the results, each tick and before an ended match is dropped.
type Achiever interface {
	TakeProgress() []gamehost.Progress
}

// CameraKeeper is a match whose spectators save cameras (gamehost.CameraSaved; TakeCameraSaves drains them). They go to the
// lobby with the results.
type CameraKeeper interface {
	TakeCameraSaves() []gamehost.CameraSaved
}

// Replayer is a match that records itself whole for its players' Replays tab (match/replay.go). ReplayTo is told where the
// finished recording is announced (gamehost.ReplaySaved, from the goroutine that finished the file: emit is safe there), once the
// runner has the match; EndReplay ends a recording still running when the match is over for the server (it ended, it was given
// up, the server stops), off the tick, and waits up to wait for its file.
type Replayer interface {
	ReplayTo(emit func(gamehost.Event))
	EndReplay(wait time.Duration)
}

// replayStopWait is how long a stopping server waits for a match's recording to be finished on disk.
const replayStopWait = 3 * time.Second

// replayTo tells a Replayer match where its recording is announced.
func (r *runner) replayTo(m Match) {
	if rp, ok := m.(Replayer); ok {
		rp.ReplayTo(r.server.emit)
	}
}

// endReplay ends a Replayer match's recording.
func (r *runner) endReplay(m Match, wait time.Duration) {
	if rp, ok := m.(Replayer); ok && m != nil {
		r.safely("replay", func() { rp.EndReplay(wait) })
	}
}

// reportResults sends the lobby the achievements' criteria, the saved cameras and the results a match has for it.
func (r *runner) reportResults(m Match) {
	if a, ok := m.(Achiever); ok {
		for _, e := range a.TakeProgress() {
			r.server.emit(e)
		}
	}
	if k, ok := m.(CameraKeeper); ok {
		for _, e := range k.TakeCameraSaves() {
			r.server.emit(e)
		}
	}
	if results, ok := m.(Resulter); ok {
		for _, e := range results.Results() {
			r.server.emit(e)
		}
	}
}

// CustomGame is a match that tells whether it is a custom game room's (match.Match.IsCustom).
type CustomGame interface{ IsCustom() bool }

// finishWait is how long the lobby has to act on a custom game's finished match (gamehost.Finished: its room's lobby
// rules take the players back to the room, restart the match or play the next map); a match still finished then sends
// its players home.
const finishWait = 5 * time.Second

// matchFinished is a match its rules ended: a queue match sends its players home at once; a custom game's is told to the
// lobby once (gamehost.Finished) and sends its players home finishWait later. Without the event the room's lobby rules
// never ran: every finished match sent its players to the room, whatever Return to Lobby said.
func (r *runner) matchFinished(m Match, at time.Time) {
	if c, ok := m.(CustomGame); !ok || !c.IsCustom() {
		r.sendFinishedHome(m)
		return
	}
	if r.finishedMatch != m {
		r.finishedMatch, r.finishedAt = m, at
		r.server.emit(gamehost.Finished{Match: m.ID()})
		return
	}
	if at.Sub(r.finishedAt) >= finishWait {
		r.sendFinishedHome(m)
	}
}

// finished reports whether the match's rules ended it.
func finished(m Match) bool {
	f, ok := m.(Finisher)
	return ok && f.Finished()
}

func gameOver(m Match) bool {
	if g, ok := m.(interface{ GameOver() bool }); ok {
		return g.GameOver()
	}
	return finished(m)
}

func (r *runner) closeRejoins() {
	if r.rankedDrops.Swap(false) {
		// A last drop may have ended the match. Send it before the close.
		r.left = append(r.left, gamehost.Finished{Match: r.id, RejoinsClosed: true})
	}
}

// sendFinishedHome sends home every player still in a match that is finished, each once: a connected game goes back to the menu
// (20304) and leaves the match when its link closes, a player whose game has not connected leaves it now and gets 20304 if the
// game still connects. It is TakeOut for each of them, so the lobby reads them as sent home, not as having left their party's
// match. A match no player is in any more has ended by then (Match.Leave). The players in but stay.
func (r *runner) sendFinishedHome(m Match, but ...gamehost.PlayerSpec) {
	for _, p := range m.Players() {
		if p.Gone() || r.sentHome[p] || named(but, p.Account()) {
			continue
		}
		r.sentHome[p] = true
		if c := r.clientOf(p); c != nil && !c.closed {
			c.goHome(r.now())
			continue
		}
		m.Leave(p, "the match is over")
	}
}

// forgetSentHome drops what the server kept of who it sent home from a match that has ended: the lobby asks about a player only
// while the player is in a match (GoingHome), and a game that still connects finds its player gone.
func (r *runner) forgetSentHome(m Match) {
	for _, p := range m.Players() {
		delete(r.sentHome, p)
	}
}
