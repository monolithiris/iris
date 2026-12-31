// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"context"
	"maps"
	"slices"
	"time"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// The games' restart in place (OW174_RESTART=inplace; the lobby asks for it through gamehost.CustomHost.RestartMatch, its
// default Restart being the games' leave and the new match's handoff). Ported from main's Server.RestartMatch and
// Client.beginRestart/finishRestart: the match is made again under its id, with the same card, on the same map and mode; each
// connected game the lobby names takes a seat in it, is told to destroy every entity it has from the server (Client.live), and
// is given to the new match as a game that loaded its map once nothing of the old match is left to arrive. A second 20300
// on the link (a new load) made the client stop sending and quit (main, seen in game), so the map is kept. HYPOTHESIS: that
// the stock server restarts this way (no capture of a stock restart; main's behaviour, kept behind its switch).

// IDKeeper is a match that may take the id of the match it replaces (RestartMatch).
type IDKeeper interface {
	KeepID(id gamehost.MatchID)
}

// handover is a link on its way to a restarted match.
type handover struct {
	match  Match
	player Player
	until  time.Time // the new match takes the link then at the latest
}

// handoverWait is the longest a restarted match waits for a game's destroys to arrive: a game that does not ack its
// datagrams still goes on.
const handoverWait = 2 * time.Second

// trackLive keeps the entities the game has from the server (Client.live), as the records queued for it create and destroy them.
func (c *Client) trackLive(u *world.EntityUpdate) {
	switch u.Op {
	case world.OpCreate:
		if c.live == nil {
			c.live = map[uint32]bool{}
		}
		c.live[u.Entity] = true
	case world.OpDestroy:
		delete(c.live, u.Entity)
	}
}

// beginRestart lets go of the old match's player and queues the destroy of every entity the game has from the server. The
// new match's player has the link from now on, but no outbox until finishRestart.
func (c *Client) beginRestart(m Match, p Player) {
	c.player.Attach(nil)
	var destroys []*world.EntityUpdate
	for _, entity := range slices.Sorted(maps.Keys(c.live)) {
		destroy := world.NewEntityUpdate(entity)
		destroy.Op = world.OpDestroy
		destroys = append(destroys, destroy)
	}
	c.QueueEntities(destroys)
	c.restart = &handover{match: m, player: p, until: c.server.now().Add(handoverWait)}
	c.match, c.player = m, p
	c.logf("restarting %s: %d entities to destroy first", m.Label(), len(destroys))
}

// finishRestart gives the new match the link once no record waits and none is in flight (a lost destroy, sent again, cannot
// then come after the new match's create of the same entity), or at the handover's end. The breakable field starts over.
func (c *Client) finishRestart(at time.Time, now float64) {
	if at.Before(c.restart.until) && (len(c.entities) > 0 || c.recordsInFlight()) {
		return
	}
	h := c.restart
	c.restart = nil
	c.breakSent, c.breakLeft, c.breakWorld = nil, [256]uint8{}, false
	c.heldRecords = nil
	for _, f := range c.inFlight {
		f.moved = nil
	}
	c.frameBits = logsFrameBits(h.match)
	h.player.Attach(c)
	h.match.MapLoaded(h.player, now)
	c.logf("[+] restarted into %s", h.match.Label())
}

// recordsInFlight reports whether a datagram not yet acked carries entity records.
func (c *Client) recordsInFlight() bool {
	for _, f := range c.inFlight {
		if len(f.records) > 0 {
			return true
		}
	}
	return false
}

// RestartMatch implements gamehost.CustomHost: ErrMatchEnded for an unknown match, ErrRestartElsewhere on another map or
// mode, else the match made again in place under its id, on the same runner. A connected game the players do not name goes to the
// menu. The new match is made off to the side, so the old one goes on while that takes.
func (s *Server) RestartMatch(ctx context.Context, id gamehost.MatchID, spec gamehost.MapSpec, players []gamehost.PlayerSpec) error {
	_, err := call2(ctx, s, func() (struct{}, error) {
		restartable := func(r *runner, old Match) error {
			if old.Ended() || r.cancelled != 0 {
				return gamehost.ErrMatchEnded
			}
			if mm, ok := old.(interface{ MapAndMode() (uint64, uint64) }); ok {
				if mapGUID, mode := mm.MapAndMode(); spec.MapGUID != mapGUID || spec.ModeGUID != mode {
					return gamehost.ErrRestartElsewhere
				}
			}
			return nil
		}
		var on *runner
		err := gamehost.ErrMatchEnded
		s.onMatch(id, func(r *runner, old Match) { on, err = r, restartable(r, old) })
		if err != nil {
			return struct{}{}, err
		}
		m, err := s.newMatch(spec, on.card, on)
		if err != nil {
			return struct{}{}, err
		}
		keeper, ok := m.(IDKeeper)
		if !ok {
			return struct{}{}, ErrNoRestartInPlace
		}
		keeper.KeepID(id)
		err = gamehost.ErrMatchEnded
		s.onMatch(id, func(r *runner, old Match) {
			if err = restartable(r, old); err == nil {
				r.restart(old, m, players)
			}
		})
		return struct{}{}, err
	})
	return err
}

// Retirer is a match a restart replaced: its players moved to the new match without leaving it, so it closes what it holds
// (files, reports) when the restart is done with it, and reads as ended.
type Retirer interface {
	Retire()
}

// restart puts the match m in the place of old.
func (r *runner) restart(old, m Match, players []gamehost.PlayerSpec) {
	paused := false
	if p, ok := old.(Pauser); ok {
		paused = p.Paused()
	}
	if starter, ok := old.(GameModeStarter); ok && starter.GameModeStarted() {
		if next, ok := m.(GameModeStarter); ok {
			next.StartGameMode()
		}
	}
	seats := map[uint64]gamehost.PlayerSpec{}
	for _, p := range players {
		seats[p.Account] = p
	}
	moved := 0
	for _, c := range r.sortedClients() {
		if c.match != old || c.closed || c.leavingSince != nil || c.player.Gone() || r.sentHome[c.player] {
			continue
		}
		seat, named := seats[c.player.Account()]
		if !named { // a seat all the same, which it leaves when its link closes: the lobby finds it by the match's id until then
			seat = gamehost.PlayerSpec{Account: c.player.Account(), Name: c.player.Name(), Team: c.player.Team()}
		}
		p, err := m.AddPlayer(seat)
		if err != nil {
			c.warnf("[!] no seat in the restarted %s: %v", m.Label(), err)
			continue
		}
		r.server.seated(r, p)
		if !named {
			c.player.Attach(nil)
			c.match, c.player = m, p
			r.sentHome[p] = true
			c.goHome(r.now())
			continue
		}
		if paused {
			c.QueueReliable(messages.TimeScaleID, jamcodec.Message{"+0x78": float32(1)}) // the new match is not paused
		}
		c.beginRestart(m, p)
		moved++
	}
	for conn, h := range r.handoffs {
		if h.match != old || h.player.Gone() {
			continue
		}
		seat, named := seats[h.player.Account()]
		if !named {
			r.letGo(conn)
			player := h.player
			r.safely("restart", func() { old.Leave(player, "the match restarted without a seat for it") }) // the lobby hears it left
			continue
		}
		if p, err := m.AddPlayer(seat); err == nil {
			h.player, h.match = p, m
			r.server.seated(r, p)
		}
	}
	r.endReplay(old, 0)
	if retired, ok := old.(Retirer); ok {
		r.safely("restart", retired.Retire)
	}
	if r.finishedMatch == old {
		r.finishedMatch = nil // the custom game's finish was told: nothing more keeps the old match for the next one's whole length
	}
	r.match = m
	r.replayTo(m)
	r.ended.Store(false)
	r.forgetSentHome(old)
	r.server.cfg.Log.Infof("[game] %s restarted in place: %d games go on in the new one", m.Label(), moved)
}
