// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/services"
)

// MaxAnnounced is the most items one PushProfile announces as new. Each is a message of its own (24901 or 24301), and a client's
// outbox is full at 4096 frames, of which a live update takes some forty. Above it the lists go out alone; they are complete.
const MaxAnnounced = 400

// PushProfile sends an account's state to its client after its profile was changed from outside the session;
// granted are the items the change gave, which are announced when they are at most MaxAnnounced.
func (s *Server) PushProfile(account *accounts.Account, granted []uint64) {
	if len(granted) > MaxAnnounced {
		granted = nil
	}
	if sess := s.profileSession(account); sess != nil {
		sess.PushState(granted)
	}
}

func (s *Server) profileSession(account *accounts.Account) *Session {
	sess := s.SessionOf(account.ID)
	if sess == nil || sess.Account() != account || !sess.LoggedIn() {
		return nil
	}
	return sess
}

// Tell sends a logged-in account's client a line of the server's own (services.SystemLine), cut to the chat's length;
// false when the account is not in the lobby.
func (s *Server) Tell(accountLo uint64, text string) bool {
	sess := s.SessionOf(accountLo)
	if sess == nil || !sess.LoggedIn() {
		return false
	}
	return sess.Send(jamgroups.ChatIn, 20400, services.SystemLine(CutText(text, s.Settings.ChatMaxRunes)))
}

// Notice messages use 42402 {+0x78 text} in group 0x5F8C3ADD to show a yellow server notice in the system feed above
// the chat (without a sender). Tell sends a red chat line instead.
const (
	noticeGroup   uint32 = 0x5F8C3ADD
	NoticeMessage uint32 = 42402
)

// Notice sends a logged-in account's client a notice, cut to the chat's length; false when the account is not in the
// lobby.
func (s *Server) Notice(accountLo uint64, text string) bool {
	sess := s.SessionOf(accountLo)
	if sess == nil || !sess.LoggedIn() {
		return false
	}
	return sess.Send(noticeGroup, NoticeMessage, content.Message{"+0x78": CutText(text, s.Settings.ChatMaxRunes)})
}

// NoticeAll sends every logged-in client a notice and gives how many it went to.
func (s *Server) NoticeAll(text string) int {
	text = CutText(text, s.Settings.ChatMaxRunes)
	sent := 0
	for _, sess := range s.Sessions() {
		if sess.LoggedIn() && sess.Send(noticeGroup, NoticeMessage, content.Message{"+0x78": text}) {
			sent++
		}
	}
	return sent
}

// PushSettings sends an account's saved settings (20802) to its client again.
func (s *Server) PushSettings(account *accounts.Account) {
	sess := s.profileSession(account)
	if sess == nil {
		return
	}
	settings, err := s.Content.Player.Settings(account.Profile)
	if err != nil {
		s.log().Warnf("[!] Settings update failed: %v", err)
		return
	}
	sess.Send(jamgroups.Lobby, 20802, settings)
}

// NotifyFriends refreshes an account's presence (27113) and card (20809) for its connected friends.
// A full list (27100) makes the client announce every online friend again.
func (s *Server) NotifyFriends(account *accounts.Account) int {
	return s.notifyFriendUpdates(account, true, true)
}

// notifyFriendUpdates sends presence before cards and game entries for each friend.
func (s *Server) notifyFriendUpdates(account *accounts.Account, cards, game bool) int {
	var activityChanged bool
	if !cards {
		activity := s.friendActivity(account)
		if sess := s.SessionOf(account.ID); sess != nil && activity != content.PresenceNone && sess.announcedActivity != activity {
			sess.announcedActivity = activity
			activityChanged = true
		}
		if !activityChanged && !game {
			return 0
		}
	}
	var presence content.Message
	if cards || activityChanged {
		presence = content.Message{"+0x78": s.Social.Presence(account)}
	}
	if cards {
		if sess := s.SessionOf(account.ID); sess != nil {
			sess.announcedActivity = s.friendActivity(account)
		}
	}
	told := 0
	for _, name := range account.Profile.Friends {
		viewer := s.onlineFriend(name)
		if viewer == nil {
			continue
		}
		if (cards || activityChanged) && viewer.Send(jamgroups.Friends, 27113, presence) {
			told++
		}
		if cards {
			records, err := s.Social.FriendCards(viewer.Account())
			if err != nil {
				viewer.Warnf("[!] Friends update failed: %v", err)
			} else {
				viewer.Send(jamgroups.Lobby, FriendCards, content.Message{"+0x78": records})
			}
		}
		if game {
			viewer.UpdateFriendGame(account)
		}
	}
	return told
}

func (s *Server) onlineFriend(name string) *Session {
	viewer := s.SessionOf(accounts.ID(name))
	if viewer == nil || !viewer.LoggedIn() {
		return nil
	}
	account := viewer.Account()
	if account == nil || account.Virtual || !accounts.SameName(account.Name, name) {
		return nil
	}
	return viewer
}

// RefreshOfflineFriends sends a session's player the presence (27113) of the friends it sees offline again, and
// returns how many records that was. The client works out "offline (4 minutes)" from the last-online time and its own
// clock only when its friends list is rebuilt, which a presence makes it do, so the text stands still until the next
// one and shows no time when the first came before the client could read its units. The caller holds the state lock,
// so that a friend who logs in meanwhile is not told offline after being told online.
func (s *Server) RefreshOfflineFriends(sess *Session) int {
	records, err := s.Social.OfflinePresence(sess.Account())
	if err != nil {
		sess.Warnf("[!] Offline friends' presence failed: %v", err)
		return 0
	}
	if len(records) == 0 || !sess.Send(jamgroups.Friends, 27113, content.Message{"+0x78": records}) {
		return 0
	}
	return len(records)
}

// NotifyParty sends the current party state to every member that is online, and the group to players who watch
// it in the group finder.
func (s *Server) NotifyParty(party *services.Party) {
	var state, channel content.Message
	for _, member := range append([]*accounts.Account(nil), party.Members...) {
		if sess := s.SessionOf(member.ID); sess != nil {
			if state == nil {
				state, channel = s.Social.PartyState(party), party.ChatChannel()
			}
			sess.SendAll(sess.partyMessages(state, channel, len(party.Members) > 1))
			s.notifyFriendActivity(member)
		}
	}
	s.NotifyWatchers(party)
}

// NotifyWatchers: 52301 refreshes a watched group while it looks for players; 52302 drops a group that stopped,
// from the client's watched list.
func (s *Server) NotifyWatchers(party *services.Party) {
	open := party.Listing != nil && party.Searching
	var group content.Message
	for _, sess := range s.Sessions() {
		if !sess.WatchedGroups[party.PartyID] {
			continue
		}
		if open {
			if group == nil {
				group = content.Message{"+0x78": s.Social.Group(party)}
			}
			sess.Send(jamgroups.Groups, 52301, group)
			sess.Logf("[group] %s's group changed (52301)", party.Leader.Name)
		} else {
			delete(sess.WatchedGroups, party.PartyID)
			sess.Send(jamgroups.Groups, 52302, content.Message{"+0x78": jamcodec.ID16Hi(party.PartyID[0], party.PartyID[1])})
			sess.Logf("[group] %s's group closed (52302)", party.Leader.Name)
		}
	}
}

// PlayerSkins is the skin theme and golden weapon a player has equipped on each hero, for the bodies the game
// server creates. The game server gets them with the player and never asks the lobby while a match runs.
func (s *Server) PlayerSkins(account *accounts.Account) map[uint64]gamehost.Skin {
	skins := map[uint64]gamehost.Skin{}
	for _, hero := range s.Content.Collection.Heroes {
		if skin := s.Content.Collection.Skin(account.Profile, hero); skin.Theme != 0 || skin.Golden {
			skins[hero] = skin
		}
	}
	return skins
}

// PlayerCosmetics is every hero's equipped sprays, emotes and voice lines: the hero's lists (+0x58, +0x88, +0x70), its
// defaults with the account's changes, each cut to the ring's four positions.
func (s *Server) PlayerCosmetics(account *accounts.Account) map[uint64]gamehost.Cosmetics {
	return s.Content.Collection.Cosmetics(account.Profile)
}

// and harmless: the match applies only the hero controls it knows.
func (s *Server) PlayerHeroSettings(account *accounts.Account) map[uint64]map[uint32]uint64 {
	return heroSettingsOf(account.Profile.Settings)
}

// heroSettingsOf reads the hero control settings out of a profile's saved settings (PlayerHeroSettings).
func heroSettingsOf(settings map[string]any) map[uint64]map[uint32]uint64 {
	block, _ := settings["+0x78"].(map[string]any)
	items, _ := block["+0x0"].([]any)
	out := map[uint64]map[uint32]uint64{}
	for _, item := range items {
		entry, _ := item.(map[string]any)
		hero, okHero := jamcodec.Uint(entry["+0x0"])
		setting, okSetting := jamcodec.Uint(entry["+0x8"])
		value, okValue := jamcodec.Uint(entry["+0x10"])
		if !okHero || !okSetting || !okValue || setting>>48 != 0x0D80 {
			continue
		}
		if out[hero] == nil {
			out[hero] = map[uint32]uint64{}
		}
		out[hero][uint32(setting&0xFFFFFFFF)] = value
	}
	return out
}
