// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"

	"openwatch/internal/game/reel"
	"openwatch/internal/jamcodec"
)

// Today's Top 5 (Career > Highlights): every player with a game gets his own best play of the match as a saved highlight. It is
// the Play of the Game's own reckoning (potg.go) for one star: the scores of the match ledger's "potg" records, a play the
// moments of one target and category in the 8 s up to it, the player's best play his highest scored one (the earliest of equal
// ones), and the reel its window [anchor - 10 s, anchor + 2 s] cut from that player's own views 2 s after each new personal best
// and held, since the views keep only 13 s (reelKeep). A cut costs a few milliseconds, so at most one highlight is cut a tick: the
// play due longest first, none while the Play of the Game's cut is due, and the Play of the Game's own bytes when it is the same
// play from the same views. At game over, after the Play of the Game is sent (or at once when the match has none, or
// highlightWait after the game over when it is never sent), each player with a game is sent his (reel.SendHighlight): 25015, 25014
// for every player with a body when it was cut, and the reel as a kind 3 transfer keyed by its UUID, whose section holds the same
// hero list (reel.WithHeroes). A play still waiting for its cut then goes when it is cut. One a player a match.
//
// Recently Captured (a highlight the player asks for with the capture key) is highlightcapture.go: its cuts go through the same
// queue, one a tick, and sendCapture sends them.

// highlightWait bounds the wait after game over when the mode gives no distribution order and sends no Play of the Game.
const highlightWait = 30.0

// potgCutWait is how many ticks a highlight's cut waits behind a Play of the Game cut that is due and not yet made: the two are
// never cut in one tick, and a Play of the Game cut that keeps finding nothing holds the highlights back no longer than this.
const potgCutWait = 8

// The kinds of a highlight's UUID (highlightUUID).
const (
	uuidTopFive = 2
	uuidCapture = 3
)

// highlightState is the match's Top 5 highlights: one play per player who starred in a scored play while his game was there.
type highlightState struct {
	plays   []*highlightPlay
	folded  int // the anchors (potgState.anchors) of the ticks before this one, already in their plays' settled bests
	cutTick int // the tick a highlight was last cut at (one a tick)
	// potgReel and potgCutTick are the Play of the Game's reel as last seen and the tick it was seen cut at (notePOTGCut)
	potgReel    []byte
	potgCutTick int
	sending     bool // the match's highlights go out (highlightSendDue)
	capture     captureState
}

// highlightPick is one play of a player and what the highlight says of it, taken when it became the player's best.
type highlightPick struct {
	rec    potgRecord
	score  float64
	hero   uint64
	skin   uint64 // the player's skin theme for hero (25015 +0x18)
	intro  uint64 // the player's highlight intro for hero (25015 +0x38)
	entity uint32 // the player entity (+0x74: the replay follows the hero it possesses)
	view   uint32 // the body the reel is seen from
	pose   *reel.Pose
}

// highlightPlay is one player's best play, its reel when cut, and whether it was sent.
type highlightPlay struct {
	player  *Player
	settled potgAnchor  // the player's best anchor of the ticks before this one, kept by value as the anchors go (no star: none)
	cand    *potgAnchor // the player's best anchor now (highlightPick's scratch)
	best    highlightPick
	has     bool
	cutAt   int           // the tick best's reel is due (0: none due)
	held    highlightPick // the play reel is of
	reel    []byte
	heroes  []reel.HeroData // every player with a body when reel was cut, the player's own hero first
	sent    bool
}

// notePOTGCut notes the tick the Play of the Game's reel was cut at: highlightCut runs after potgCut each tick (reels.go), so
// a reel it has not seen yet was cut this tick, and no highlight is cut beside it.
func (h *highlightState) notePOTGCut(potg []byte, tick int) {
	if len(potg) > 0 && (len(h.potgReel) == 0 || &h.potgReel[0] != &potg[0]) {
		h.potgReel, h.potgCutTick = potg, tick
	}
}

// samePlay is whether two records name one play: the tick, target and category of its anchor.
func samePlay(a, b potgRecord) bool {
	return a.tick == b.tick && a.target == b.target && a.key == b.key
}

// playOf is the player's play, made on its first scored anchor.
func (h *highlightState) playOf(p *Player) *highlightPlay {
	for _, pl := range h.plays {
		if pl.player == p {
			return pl
		}
	}
	pl := &highlightPlay{player: p}
	h.plays = append(h.plays, pl)
	return pl
}

// highlightPick moves each player's best play as potgPick moves the match's: the highest scored anchor he stars in, the earliest
// of equal ones. Only the anchors of this tick can change (potgAnchorAt scores only the record's tick), so those of the ticks
// before are folded into each player's settled best once, and a pick reads those of this tick only.
func (m *Match) highlightPick() {
	s := &m.potg
	h := &m.top
	open := len(s.anchors)
	for open > h.folded && s.anchors[open-1].rec.tick == m.tick {
		open--
	}
	better := func(best, a *potgAnchor) *potgAnchor {
		if best == nil || a.score > best.score {
			return a
		}
		return best
	}
	scored := func(a *potgAnchor) *highlightPlay {
		if a.star == nil || a.score <= 0 || !a.star.HasClient() {
			return nil
		}
		return h.playOf(a.star)
	}
	settled := func(pl *highlightPlay) *potgAnchor {
		if pl.settled.star == nil {
			return nil
		}
		return &pl.settled
	}
	for i := h.folded; i < open; i++ {
		if pl := scored(&s.anchors[i]); pl != nil {
			pl.settled = *better(settled(pl), &s.anchors[i])
		}
	}
	h.folded = open
	for _, pl := range h.plays {
		pl.cand = settled(pl)
	}
	for i := open; i < len(s.anchors); i++ {
		if pl := scored(&s.anchors[i]); pl != nil {
			pl.cand = better(pl.cand, &s.anchors[i])
		}
	}
	for _, pl := range h.plays {
		if pl.cand != nil {
			m.highlightBest(pl, pl.cand)
		}
	}
}

// highlightBest makes a the player's best play; a new one is cut 2 s after its anchor, unless its reel is already held.
func (m *Match) highlightBest(pl *highlightPlay, a *potgAnchor) {
	if pl.has && samePlay(pl.best.rec, a.rec) {
		pl.best.score = a.score
		if samePlay(pl.held.rec, a.rec) {
			pl.held.score = a.score
		}
		return
	}
	p := pl.player
	hero := p.heroGUID()
	pl.best = highlightPick{rec: a.rec, score: a.score, hero: hero, skin: uint64(p.skinFor(hero).Theme), intro: p.intros[hero],
		entity: p.entity, view: p.body, pose: m.potgPose(p)}
	pl.has = true
	if pl.reel != nil && samePlay(pl.held.rec, a.rec) {
		pl.held.score, pl.cutAt = a.score, 0
		return
	}
	pl.cutAt = a.rec.tick + potgLead
}

// highlightCut cuts viewer's best play or capture once it is due, from viewer's own views, and sends it when it may go.
func (m *Match) highlightCut(viewer *Player) {
	m.highlightSendDue()
	m.captureRound()
	s := &m.potg
	h := &m.top
	h.notePOTGCut(s.reel, m.tick)
	var pl *highlightPlay
	for _, q := range h.plays {
		if q.player == viewer && q.cutAt != 0 && m.tick >= q.cutAt {
			pl = q
		}
	}
	if pl != nil && s.reel != nil && s.cutAt == 0 && s.star == viewer && samePlay(s.best, pl.best.rec) {
		m.highlightHold(pl, s.reel) // the Play of the Game's cut of this very play from these views
		return
	}
	potgDue := s.has && s.cutAt != 0 && m.tick >= s.cutAt && m.tick < s.cutAt+potgCutWait
	if h.cutTick == m.tick || h.potgCutTick == m.tick || potgDue {
		return
	}
	play, job := h.next(m.tick)
	switch {
	case play != nil && play.player == viewer:
		h.cutTick = m.tick
		m.highlightCutPlay(viewer, play)
	case job != nil && job.player == viewer:
		h.cutTick = m.tick
		m.captureCut(job)
	}
}

// highlightCutPlay cuts a player's best play from his own views.
func (m *Match) highlightCutPlay(viewer *Player, pl *highlightPlay) {
	from, to := pl.best.rec.tick-potgBefore, min(m.tick, pl.best.rec.tick+potgLead)
	data, err := m.cutReel(viewer, pl.best.view, from, to, m.deps.Messages)
	if err != nil {
		m.warnf("[reel] highlight of %s: %v", viewer.Name(), err)
	}
	if len(data) == 0 {
		pl.cutAt = 0 // nothing to cut: the play keeps no reel of its own (a held earlier one stays)
		if m.top.sending {
			m.highlightSendTo(pl)
		}
		return
	}
	m.highlightHold(pl, data)
}

// next is the cut due longest, of a player still there: a best play or a capture (the earliest tick; a play before a capture
// of the same tick, then the earliest scored or asked).
func (h *highlightState) next(tick int) (*highlightPlay, *captureJob) {
	var first *highlightPlay
	for _, pl := range h.plays {
		if pl.cutAt == 0 || tick < pl.cutAt || pl.player.gone || !pl.player.HasClient() {
			continue
		}
		if first == nil || pl.cutAt < first.cutAt {
			first = pl
		}
	}
	var job *captureJob
	for _, j := range h.capture.queue {
		if !j.player.gone && j.player.HasClient() && (job == nil || j.tick < job.tick) {
			job = j
		}
	}
	if job != nil && (first == nil || job.tick < first.cutAt) {
		return nil, job
	}
	return first, nil
}

// highlightHold keeps a cut as the player's highlight, with the heroes of the players in it.
func (m *Match) highlightHold(pl *highlightPlay, data []byte) {
	pl.held, pl.reel, pl.cutAt = pl.best, data, 0
	pl.heroes = m.highlightHeroes(pl.player, pl.best.hero)
	if m.top.sending {
		m.highlightSendTo(pl)
	}
}

// highlightHeroes is a highlight's hero list: the player's hero of the play first, then every other player with a body.
// INFERRED (the retail files: one entry per player in the reel): a bot of the training kind, which is not a player, is left out.
func (m *Match) highlightHeroes(p *Player, hero uint64) []reel.HeroData {
	out := []reel.HeroData{heroData(p, hero)}
	for _, q := range m.players {
		if q == p || q.gone || !q.hasBody || q.heroGUID() == 0 {
			continue
		}
		out = append(out, heroData(q, q.heroGUID()))
	}
	return out
}

// heroData is a player's HeroData for a hero: his skin, intro, sprays, voice lines and emotes on it (the low 32 bits of each
// GUID), as the retail files carry them (the client run that played a highlight from the menu sent no sprays, and played).
func heroData(p *Player, hero uint64) reel.HeroData {
	low := func(ids []uint64) []uint32 {
		out := make([]uint32, 0, len(ids))
		for _, id := range ids {
			out = append(out, uint32(id))
		}
		return out
	}
	c := p.cosmetics[hero]
	return reel.HeroData{Hero: hero, Skin: uint32(p.skinFor(hero).Theme), Intro: uint32(p.intros[hero]),
		Sprays: low(c.Sprays), VoiceLines: low(c.VoiceLines), Emotes: low(c.Emotes)}
}

// heroPreloadSeconds is how long a client keeps the cosmetics the game over preloads (reel.PreloadHeroes): the Play of the
// Game, played after the end's sequence, and the Top 5 highlights after it.
const heroPreloadSeconds = 120

// preloadHeroes is the game over's 25013 to every player with a game: the cosmetics of every player with a body, so a Play
// of the Game or a highlight that plays his spray has its asset loaded (reel.PreloadHeroes).
func (m *Match) preloadHeroes() {
	var heroes []reel.HeroData
	for _, q := range m.players {
		if !q.gone && q.hasBody && q.heroGUID() != 0 {
			heroes = append(heroes, heroData(q, q.heroGUID()))
		}
	}
	if len(heroes) == 0 {
		return
	}
	for _, p := range m.players {
		if !p.gone && p.HasClient() {
			reel.PreloadHeroes(p, heroes, heroPreloadSeconds)
		}
	}
}

// highlightSendDue starts the highlights after the Play of the Game's send, at once with no scored play, or after the wait.
func (m *Match) highlightSendDue() {
	if m.top.sending || !m.over() {
		return
	}
	if !m.potg.sent && m.potg.has && m.now-m.overAt.Get() < highlightWait {
		return
	}
	m.beginHighlightSend(m.potg.sent)
}

// beginHighlightSend sends each held reel once. An authored distribution can arrive before a better play is cut.
func (m *Match) beginHighlightSend(waitForCuts bool) {
	h := &m.top
	if h.sending {
		return
	}
	h.sending = true
	for _, pl := range h.plays {
		if !waitForCuts || pl.cutAt == 0 {
			m.highlightSendTo(pl)
		}
	}
}

// highlightSendTo sends a player his highlight once, when its reel is held and his game is there.
func (m *Match) highlightSendTo(pl *highlightPlay) {
	p := pl.player
	if pl.sent || pl.reel == nil || p.gone || !p.HasClient() {
		return
	}
	pl.sent = true
	pick := pl.held
	m.killCams++ // the match's replay ids (killCamReel)
	h := reel.Highlight{UUID: m.highlightUUID(p, uint32(pick.rec.tick), uuidTopFive), Type: pick.rec.key, Time: m.unixTime(),
		Score: float32(pick.score), Info: reel.Candidate{Hero: pick.hero, Skin: pick.skin, Intro: pick.intro, Name: p.Name(),
			POTG: m.potg.has && m.potg.star == p && samePlay(m.potg.best, pick.rec), Entity: pick.entity, ReplayID: m.killCams, Pose: pick.pose}}
	file, err := reel.WithHeroes(pl.reel, pl.heroes)
	if err == nil {
		_, err = reel.SendHighlight(untapped{p}, m.combat.ReelIDs(), h, pl.heroes, file)
	}
	if err != nil {
		m.warnf("[reel] highlight to %s: %v", p.Name(), err)
		return
	}
	m.logf("highlight: replay %d to %s (%d bytes, %d heroes, hero %X, tick %d, score %g, play of the game %v)",
		h.Info.ReplayID, p.Name(), len(file), len(pl.heroes), pick.hero, pick.rec.tick, pick.score, h.Info.POTG)
}

// sendCapture sends a finished reel to p as a capture (Recently Captured: 25015 +0x8E), with the heroes of the players in it (none
// given: those of now) under uuid (zero: a fresh one), the UUID its 25018 answer named.
func (m *Match) sendCapture(p *Player, data []byte, heroes []reel.HeroData, uuid [2]uint64) error {
	if p.gone || !p.HasClient() {
		return errors.New("match: a capture for a player without a game")
	}
	if len(heroes) == 0 {
		heroes = m.highlightHeroes(p, p.heroGUID())
	}
	file, err := reel.WithHeroes(data, heroes)
	if err != nil {
		return err
	}
	if uuid == ([2]uint64{}) {
		uuid = m.highlightUUID(p, uint32(m.tick), uuidCapture)
	}
	m.killCams++
	hero := heroes[0].Hero
	h := reel.Highlight{UUID: uuid, Time: m.unixTime(), Manual: true,
		Info: reel.Candidate{Hero: hero, Skin: uint64(p.skinFor(hero).Theme), Intro: p.intros[hero], Name: p.Name(), Entity: p.entity,
			ReplayID: m.killCams, Pose: m.potgPose(p)}}
	_, err = reel.SendHighlight(untapped{p}, m.combat.ReelIDs(), h, heroes, file)
	return err
}

// highlightUUID is a highlight's UUID, unique to the match, the player and low (the client names its file by it): the match's
// start in Unix nanoseconds with kind in the top bits, the player's account and low (a Top 5 play's tick, a capture's request).
func (m *Match) highlightUUID(p *Player, low uint32, kind uint64) [2]uint64 {
	return [2]uint64{uint64(m.started*1e9)&^(0xF<<60) | kind<<60 | 1, p.account<<32 | uint64(low)}
}

// unixTime is now in Unix seconds, the clock the client's prune compares 25015 +0x48 with: the match clock is Unix time
// (server.matchClock); a clock that starts near 0 (a test's) counts from the match's start.
func (m *Match) unixTime() uint64 {
	if m.now >= 1e9 {
		return uint64(m.now)
	}
	return uint64(m.started + max(m.now, 0))
}

// untapped sends to a player's game past the reels' tap (reelTap): a highlight's messages are in the combat group, and a reel
// that carried them would open a highlight again when it plays. HYPOTHESIS (not run): what the client does with a 25015 in a
// reel's notices.
type untapped struct{ p *Player }

func (u untapped) QueueReliable(id uint32, value jamcodec.Message) {
	if t, ok := u.p.out.(*reelTap); ok {
		t.out.QueueReliable(id, value)
		return
	}
	u.p.QueueReliable(id, value)
}

func (u untapped) QueuePiece(body []byte, urgent bool) { u.p.QueuePiece(body, urgent) }
