// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/lobby/matchmaker"
)

// friendActivity reads the lobby's actual party and joined-match state under the state lock.
func (s *Server) friendActivity(account *accounts.Account) content.PresenceActivity {
	if s.PresenceRoot == nil || account.Virtual || account.Status == content.StatusOffline {
		return content.PresenceNone
	}
	sess := s.SessionOf(account.ID)
	if sess == nil || !sess.LoggedIn() {
		return content.PresenceNone
	}
	if sess.presenceMatch != (gamehost.MatchID{}) && sess.presenceMatch == s.MatchLobbies[account.ID] {
		if sess.presenceSpectator {
			return content.PresenceSpectating
		}
		return sess.matchActivity
	}
	party := s.Social.PartyIfAny(account)
	if (party != nil && party.Custom != nil) || s.Social.GuestRoom(account) != nil {
		return content.PresenceCustomLobby
	}
	if party != nil && len(party.Members) > 1 {
		return content.PresenceInGroup
	}
	return content.PresenceInMenus
}

// SetFriendMatch updates the activity from the game server's active match.
func (s *Session) SetFriendMatch(joined gamehost.Joined) {
	s.presenceMatch = joined.Match
	s.presenceSpectator = joined.Team == gamehost.SpectatorTeam
	switch {
	case joined.Match == (gamehost.MatchID{}):
		s.matchActivity = content.PresenceNone
		return
	case guidname.IsPracticeRange(joined.Map, joined.Mode):
		s.matchActivity = content.PresencePracticeRange
		return
	case joined.Mode == guidname.ModeTutorial:
		s.matchActivity = content.PresenceTutorial
		return
	case joined.Custom:
		s.matchActivity = content.PresenceCustomMatch
		return
	case joined.Mode == guidname.ModeSkirmish:
		s.matchActivity = content.PresenceSkirmish
		return
	}
	card, versusAI := joined.Card, false
	if mm, ok := s.Server.Matchmaker.(*matchmaker.Matchmaker); ok && card != 0 {
		rules, known := mm.Rules(card)
		versusAI = len(rules.AI) != 0
		if !known {
			card = guidname.CardQuickPlay // an unknown card uses the matchmaker's Quick Play rules
		}
	}
	switch content.QueueMode(card, joined.Ranked, versusAI) {
	case catalog.ModeQuickPlay:
		s.matchActivity = content.PresenceQuickPlay
	case catalog.ModeCompetitive:
		s.matchActivity = content.PresenceCompetitive
	case catalog.ModeVersusAI:
		s.matchActivity = content.PresenceVersusAI
	case catalog.ModeArcade:
		s.matchActivity = content.PresenceArcade
	default:
		s.matchActivity = content.PresenceInMatch
	}
}

// SetFriendMatchTeam updates activity when the active match changes the player's spectator seat.
func (s *Session) SetFriendMatchTeam(ev gamehost.TeamChanged) {
	spectator := ev.Team == gamehost.SpectatorTeam
	if ev.Match == (gamehost.MatchID{}) || ev.Match != s.presenceMatch || s.presenceSpectator == spectator {
		return
	}
	s.presenceSpectator = spectator
	s.Server.notifyFriendActivity(s.Account())
}

// notifyFriendActivity refreshes a changed rich-presence label.
func (s *Server) notifyFriendActivity(account *accounts.Account) {
	s.notifyFriendUpdates(account, false, false)
}
