// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"cmp"
	"net/netip"
	"sync"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

// matchPlayer is a session as the matchmaker sees it. A session has exactly one, so the matchmaker can tell
// whether the player it knew is still the one connected.
type matchPlayer struct{ *Session }

var _ matchmaker.Player = (*matchPlayer)(nil)

// Tournament implements matchmaker.Player: every game is a retail one.
func (p *matchPlayer) Tournament() bool { return false }

// Online implements matchmaker.Player: this is the account's current connection and it is logged in.
func (p *matchPlayer) Online() bool {
	return p.LoggedIn() && p.Server.SessionOf(p.Account().ID) == p.Session
}

// Addrs implements matchmaker.Player: GameHost, else ReachHost, else lobby LocalAddr.
func (p *matchPlayer) Addrs() string {
	if host := cmp.Or(p.GameHost(), p.ReachHost()); host != "" {
		return host
	}
	if addr, err := netip.ParseAddrPort(p.conn.LocalAddr().String()); err == nil {
		return addr.Addr().String()
	}
	return ""
}

// MatchPlayer is the session as the matchmaker sees it.
func (s *Session) MatchPlayer() matchmaker.Player { return s.player }

// matchEnv is the lobby as the matchmaker sees it.
type matchEnv struct{ s *Server }

// MatchEnv is what a matchmaker needs of this server.
func (s *Server) MatchEnv() matchmaker.Env { return matchEnv{s} }

var _ matchmaker.Env = matchEnv{}

func (e matchEnv) Player(account uint64) matchmaker.Player {
	if sess := e.s.SessionOf(account); sess != nil {
		return sess.player
	}
	return nil
}

func (e matchEnv) Account(account uint64) *accounts.Account {
	a, _ := e.s.Accounts.ByID(account)
	return a
}

func (e matchEnv) Rejoinable(match gamehost.MatchID) map[uint64]int {
	out := map[uint64]int{}
	for account, left := range e.s.Rejoins {
		if left.Match == match {
			out[account] = left.Team
		}
	}
	return out
}

func (e matchEnv) Game() gamehost.GameHost { return e.s.Game }

func (e matchEnv) Social() *services.Social { return e.s.Social }

func (e matchEnv) Content() *content.Content { return e.s.Content }

func (e matchEnv) PlayerSkins(a *accounts.Account) map[uint64]gamehost.Skin {
	return e.s.PlayerSkins(a)
}

func (e matchEnv) PlayerCosmetics(a *accounts.Account) map[uint64]gamehost.Cosmetics {
	return e.s.PlayerCosmetics(a)
}

func (e matchEnv) PlayerHeroSettings(a *accounts.Account) map[uint64]map[uint32]uint64 {
	return e.s.PlayerHeroSettings(a)
}

func (e matchEnv) NotifyParty(party *services.Party) { e.s.NotifyParty(party) }

func (e matchEnv) StateLock() sync.Locker { return e.s.StateLocker() }

func (e matchEnv) ForgetMatchLobby(account uint64) { delete(e.s.MatchLobbies, account) }

func (e matchEnv) QueueFound(account uint64) {
	if e.s.QueueFound != nil {
		e.s.QueueFound(account)
	}
}

func (e matchEnv) EndSearch(account uint64) {
	if sess := e.s.SessionOf(account); sess != nil && e.s.QueueLeaving != nil {
		e.s.QueueLeaving(sess, e.s.Social.PartyOf(sess.Account()))
	}
}

func (e matchEnv) Infof(format string, args ...any) { e.s.log().Infof(format, args...) }

func (e matchEnv) Warnf(format string, args ...any) { e.s.log().Warnf(format, args...) }
