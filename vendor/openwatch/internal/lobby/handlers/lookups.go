// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"fmt"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
)

// Requests that ask for information: player names, career profiles, leaderboards, the store and league
// live matches.

// noOWLMatch is the answer to 42600: no live match.
func noOWLMatch() content.Message { return content.Message{"+0x78": true, "+0x80": []any{}} }

func registerLookups(s *lobby.Server) {
	r := s.Router
	r.Add(jamgroups.NameQuery, 58202, playerNames)
	r.Add(jamgroups.OWLPoll, 42600, owlLiveMatches)
	r.Add(jamgroups.MigrationOut, 60002, consoleLinkStatus)
	r.Add(jamgroups.SocialOut, 22206, careerProfile)
	r.Add(jamgroups.LeaderboardOut, 39100, leaderboard)
	r.Add(jamgroups.StoreQuery, 26500, store)
}

func playerNames(sess *lobby.Session, value jamcodec.Message) {
	names := []any{}
	for _, id := range jamcodec.ListAt(value, "+0x78") {
		playerID, _ := id.(jamcodec.Message)
		lo := jamcodec.UintAt(playerID, "+0x0")
		name := fmt.Sprintf("Player%d", lo&0xFFFF)
		if account, _ := sess.Server.Accounts.ByID(lo); account != nil {
			name = account.Name
		}
		names = append(names, content.Message{"+0x0": playerID, "+0x10": 0, "+0x18": name})
	}
	sess.Send(jamgroups.NameReply, 58301, content.Message{"+0x78": names})
}

func owlLiveMatches(sess *lobby.Session, _ jamcodec.Message) {
	sess.Send(jamgroups.OWLLive, 43200, noOWLMatch())
}

// The 59902 reader passes the link list at +0x80 to the client's console-link graph.
func consoleLinkStatus(sess *lobby.Session, _ jamcodec.Message) {
	sess.Send(jamgroups.Migration, 59902, jamcodec.Message{"+0x80": []any{}})
}

const (
	profileVisibilityKey = 0xE065EF
	profileFriendsOnly   = 0
	profilePublic        = 2
	profileGroupsOnly    = 3
)

func careerProfile(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	target := jamcodec.MessageAt(value, "+0x88")
	lo := jamcodec.UintAt(target, "+0x0")
	account, _ := s.Accounts.ByID(lo)
	if account == nil {
		if target == nil {
			target = jamcodec.Message{}
		}
		sess.Send(jamgroups.Profiles, 39001, jamcodec.Message{"+0x78": target, "+0x88": 1})
		sess.Logf("[>>>] Career profile for 0x%x", lo)
		return
	}
	identity := content.IdentityFor(account.ID)
	identity.Patched = sess.Ident().Patched // the viewer's: this client is the one that shows the profile
	visible := careerProfileVisible(sess, account)
	sess.SendAll(s.Content.Career.Profile(account.Profile, identity, jamcodec.MessageAt(value, "+0x78"), visible))
	sess.Logf("[>>>] Career profile for %s", account.Name)
}

func careerProfileVisible(sess *lobby.Session, owner *accounts.Account) bool {
	viewer := sess.Account()
	if viewer == owner {
		return true
	}
	visibility, _ := content.SavedValue(owner.Profile, profileVisibilityKey)
	switch visibility {
	case profilePublic:
		return true
	case profileFriendsOnly:
		return friendOf(owner, viewer)
	case profileGroupsOnly:
		party := sess.Server.Social.PartyIfAny(owner)
		return party != nil && party.HasMember(viewer)
	}
	return false
}

func leaderboard(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	request := jamcodec.MessageAt(value, "+0x78")
	if request == nil {
		request = jamcodec.Message{}
	}
	me := content.BoardPlayer{Name: sess.Account().Name, Profile: sess.Profile(), Identity: sess.Ident()}
	friends := map[string]bool{}
	for _, name := range sess.Profile().Friends {
		friends[strings.ToLower(name)] = true
	}
	page := s.Content.Leaderboard.Page(request, s.LeaderboardPlayers, me, friends)
	sess.Send(jamgroups.Profiles, 39000, page)
	rows := len(jamcodec.ListAt(jamcodec.MessageAt(page, "+0x78"), "+0x0"))
	sess.Logf("[>>>] Leaderboard 0x%016X page %d: %d rows", jamcodec.UintAt(request, "+0x0"), jamcodec.UintAt(request, "+0x8"), rows)
}

// store answers the shop's request (26500) with its empty message (26404) and an empty product catalog (26400).
func store(sess *lobby.Session, _ jamcodec.Message) {
	sess.Send(jamgroups.Store, 26404, content.Message{})
	sess.Send(jamgroups.Store, 26400, content.Message{
		"+0x78": uint64(catalog.RegionOf(sess.Profile().Region).Currency),
		"+0x80": []any{},
	})
}
