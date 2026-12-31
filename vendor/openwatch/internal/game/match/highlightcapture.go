// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/reel"
	"openwatch/internal/game/server"
	"openwatch/internal/jamcodec"
)

// Recently Captured: the capture key sends ClientOutInstance 21622 and the server answers 25018 at once
// (reel.Answer): "Highlight requested!" with the capture's UUID, "Highlights unavailable." when nothing of the player is recorded,
// or "Highlight limit reached!" past captureRoundMost a round or captureMatchMost a match (the client's own strings: "3 highlights
// per round (max. 36)"). A requested capture is the player's last captureTicks as his own views hold them, cut through the
// highlights' queue (one cut a tick, none on the Play of the Game's tick, highlight.go) and sent at once as a capture
// (sendCapture: 25015 with +0x8E, 25014 for every player with a body, the kind 3 reel keyed by the UUID), during the match, as
// retail's "Highlight received!" toast says it comes. The order 25018, then 25015 is INFERRED (the client: 25018's +0x90
// opens a request the reel of its UUID completes, 25015 opens the pending highlight); gap-highlight-capture-request.

// The capture limits: retail's client says "3 highlights per round (max. 36)".
const (
	captureRoundMost = 3
	captureMatchMost = 36
)

// captureTicks is a capture's length: the 12 s a Top 5 reel spans, the newest the 13 s views keep (reelKeep). HYPOTHESIS: the
// request's two f32 (+0x80, +0x84) are not read as a window, since what they hold is not known; they are logged.
const captureTicks = potgBefore + potgLead

// captureState is the match's captures: the rounds seen, each player's count, and the cuts waiting.
type captureState struct {
	round   int  // the playing phases the mode has begun (noteControl's playing message)
	playing bool // the mode held the playing message at the last look
	counts  map[*Player]*captureCount
	queue   []*captureJob
}

// captureCount is one player's captures: of the match, and of the round last asked in.
type captureCount struct {
	round, inRound, total int
	refused               bool // a refusal was logged this round
}

// captureJob is a capture asked for and not yet cut: the player, the request's tick (the window's end) and its UUID.
type captureJob struct {
	player  *Player
	tick    int
	request int32
	uuid    [2]uint64
}

// RequestHighlight implements server.HighlightRequester: a player's capture request (21622).
func (m *Match) RequestHighlight(sp server.Player, value jamcodec.Message) {
	p := m.playerOf(sp)
	if p == nil || p.gone || !p.HasClient() {
		return
	}
	c := &m.top.capture
	if c.counts == nil {
		c.counts = map[*Player]*captureCount{}
	}
	n := c.counts[p]
	if n == nil {
		n = &captureCount{round: c.round}
		c.counts[p] = n
	}
	if n.round != c.round {
		n.round, n.inRound, n.refused = c.round, 0, false
	}
	a := reel.Answer{Request: int32(jamcodec.IntAt(value, "+0x78"))}
	ticks, _ := m.reels.Entities.Window(p.reelKey(), m.tick-captureTicks, m.tick)
	switch {
	case len(ticks) == 0:
		a.Unavailable = true
	case n.inRound >= captureRoundMost || n.total >= captureMatchMost:
	default:
		n.inRound++
		n.total++
		a.Requested = true
		a.UUID = m.highlightUUID(p, uint32(a.Request), uuidCapture)
		c.queue = append(c.queue, &captureJob{player: p, tick: m.tick, request: a.Request, uuid: a.UUID})
	}
	untapped{p}.QueueReliable(reel.HighlightAnswerID, a.Message())
	switch {
	case a.Requested:
		m.logf("highlight capture: %s asked (request %d, %d this round, %d of the match; +0x7C %d +0x80 %g +0x84 %g +0x88 %d)",
			p.Name(), a.Request, n.inRound, n.total, jamcodec.IntAt(value, "+0x7C"), floatAt(value, "+0x80"), floatAt(value, "+0x84"),
			jamcodec.IntAt(value, "+0x88"))
	case !n.refused:
		n.refused = true
		m.logf("highlight capture: %s refused (request %d, unavailable %v, %d this round, %d of the match)",
			p.Name(), a.Request, a.Unavailable, n.inRound, n.total)
	}
}

// floatAt is a decoded f32 field, 0 when absent.
func floatAt(m jamcodec.Message, key string) float64 {
	f, _ := m[key].(float64)
	return f
}

// captureRound counts the mode's playing phases, the rounds the limit counts by: a match whose mode never plays is one round.
func (m *Match) captureRound() {
	c := &m.top.capture
	if m.modePlay.playing && !c.playing {
		c.round++
	}
	c.playing = m.modePlay.playing
}

// captureCut cuts a capture from its player's own views, the captureTicks up to its request, and sends it.
func (m *Match) captureCut(job *captureJob) {
	c := &m.top.capture
	for i, j := range c.queue {
		if j == job {
			c.queue = append(c.queue[:i:i], c.queue[i+1:]...)
			break
		}
	}
	p := job.player
	data, err := m.cutReel(p, p.body, job.tick-captureTicks, job.tick, m.deps.Messages)
	if err == nil && len(data) > 0 {
		err = m.sendCapture(p, data, nil, job.uuid)
	}
	if err != nil {
		m.warnf("[reel] highlight capture of %s: %v", p.Name(), err)
		return
	}
	if len(data) == 0 {
		m.warnf("[reel] highlight capture of %s: nothing recorded to cut", p.Name())
		return
	}
	m.logf("highlight capture: request %d of %s sent (%d bytes, ticks %d to %d)", job.request, p.Name(), len(data), job.tick-captureTicks, job.tick)
}
