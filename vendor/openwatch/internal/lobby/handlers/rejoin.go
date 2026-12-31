// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"errors"

	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/tasks"
)

// Rejoin Match lets a player who dropped from a competitive match reconnect from the main menu.
//
// The main menu shows REJOIN MATCH in place of PLAY while the client holds a type-4 (GAME_QUEUE) match lobby for a
// ranked queue card. Pressing it sends 52901 {+0x78 lobby id}.
//
// The lobby tracks dropped competitive players in Server.Rejoins and sends a type-4 53000 match lobby immediately or
// after menu ready on relogin. On 52901 the player rejoins their team and role; if the rejoin window expires, the
// early leave is recorded.

const rejoinMatchID = 52901 // {+0x78 lobby id}

func registerRejoin(s *lobby.Server, q *queueHandlers) {
	s.Router.AddFanOut(jamgroups.MatchLobbyOut, rejoinMatchID, q.rejoinMatch)
}

// lobbyIDAt is the match lobby id of a 529xx request (+0x78).
func lobbyIDAt(value jamcodec.Message) gamehost.MatchID {
	pair := jamcodec.ListAt(jamcodec.MessageAt(value, "+0x78"), "+0x0")
	if len(pair) != 2 {
		return gamehost.MatchID{}
	}
	lo, _ := jamcodec.Uint(pair[0])
	hi, _ := jamcodec.Uint(pair[1])
	return gamehost.MatchID{int64(lo), int64(hi)}
}

// keepDrop reports whether this departure stays pending for Rejoin Match.
func keepDrop(s *lobby.Server, sess *lobby.Session, ev gamehost.Left) bool {
	drop, pending := s.Rejoins[ev.Account]
	if l := s.RankedLeaves[ev.Account]; l.Match == ev.Match && l.Asked {
		if pending && drop.Match == ev.Match {
			finishDrop(s, drop)
			return true
		}
		return false
	}
	if pending && drop.Match == ev.Match {
		if !drop.Joining {
			return true
		}
		drop.Joining = false
	} else {
		if !ev.Dropped || !ev.Ranked || ev.Card == 0 {
			return false
		}
		if pending {
			finishDrop(s, drop)
		}
		now := s.Now()
		drop = lobby.Rejoin{Left: ev, At: now, Safe: safeToLeave(s, ev, now)}
		noticeSafeLeaveAt(s, ev, now.Add(s.Settings.LeaveRules.SafeLeave))
	}
	s.Rejoins[ev.Account] = drop
	if sess != nil {
		offerRejoin(sess)
	}
	return true
}

func finishDrop(s *lobby.Server, drop lobby.Rejoin) {
	delete(s.Rejoins, drop.Account)
	hideRejoin(s, drop.Account, drop.Match)
	competitiveLeft(s, drop.Left, &drop)
	leftEarly(s, drop.Left)
}

func hideRejoin(s *lobby.Server, account uint64, match gamehost.MatchID) {
	if id, ok := s.MatchLobbies[account]; !ok || id != match {
		return
	}
	delete(s.MatchLobbies, account)
	if sess := s.SessionOf(account); sess != nil {
		sess.Send(jamgroups.MatchLobby, lobbyLeft, lobbyLeftMessage(match))
	}
}

// offerRejoin gives the client the match lobby of the match it may rejoin, which shows REJOIN MATCH on its main menu.
// The caller holds the state lock.
func offerRejoin(sess *lobby.Session) {
	s := sess.Server
	drop, ok := s.Rejoins[sess.Account().ID]
	if !ok || drop.Joining || s.Game == nil {
		return
	}
	ctx, cancel := hostContext(s)
	defer cancel()
	if players, err := s.Game.Lineup(ctx, drop.Match); err != nil || len(players) == 0 {
		return
	}
	key := content.Message{"+0x0": content.Message{"+0x0": drop.Card}}
	if sess.Send(jamgroups.MatchLobby, lobbyState, matchmaker.MatchLobby(key, drop.Match)) {
		s.MatchLobbies[drop.Account] = drop.Match
		sess.Logf("[>>>] Rejoin Match offered: %s (53000)", drop.Match.Label())
	}
}

// offerRejoinLater is offerRejoin from outside a handler, once the menu is ready after a login.
func offerRejoinLater(ctx context.Context, sess *lobby.Session) {
	s := sess.Server
	tasks.Contain(sess, "the Rejoin Match offer", func() {
		s.LockState()
		defer s.UnlockState()
		if ctx.Err() == nil {
			offerRejoin(sess)
		}
	})
}

// rejoinMatch is rejoinMatchID: Rejoin Match on the main menu.
func (q *queueHandlers) rejoinMatch(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	account := sess.Account().ID
	id := lobbyIDAt(value)
	drop, ok := s.Rejoins[account]
	if !ok {
		sess.Logf("[<<<] Rejoin Match (52901) for %s: no match to rejoin", id.Label())
		if s.MatchLobbies[account] == (gamehost.MatchID{}) {
			sess.Send(jamgroups.MatchLobby, lobbyLeft, lobbyLeftMessage(id))
		}
		return
	}
	if drop.Match != id || drop.Joining {
		return
	}
	if err := q.mm.Rejoin(account, drop.Match, drop.Team, drop.Role, drop.Card); err != nil {
		if errors.Is(err, gamehost.ErrMatchEnded) || errors.Is(err, gamehost.ErrMatchFull) {
			hideRejoin(s, account, id)
		}
		sess.Logf("[<<<] Rejoin Match (52901): %v", err)
		return
	}
	drop.Joining = true
	s.Rejoins[account] = drop
	sess.Logf("[<<<] Rejoin Match (52901): handoff to %s", id.Label())
}
