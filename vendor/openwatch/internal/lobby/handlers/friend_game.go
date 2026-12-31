// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"slices"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
)

const (
	joinFriendAction     = 0
	legacyBrowserAction  = 1
	spectateFriendAction = 2
	joinBrowserAction    = 3
	browserRequestSource = 4
)

// Join and spectate friend actions send 52900 with the same lobby and request pair and distinct actions at +0x99.
func joinMatchLobby(sess *lobby.Session, value jamcodec.Message) {
	kind, action := jamcodec.UintAt(value, "+0x98"), jamcodec.IntAt(value, "+0x99")
	switch {
	case action == legacyBrowserAction && (kind == customLobbyType || kind == 0),
		action == joinBrowserAction && kind == customLobbyType,
		action == spectateFriendAction && kind == customLobbyType && jamcodec.UintAt(value, "+0x9C") == browserRequestSource,
		action == joinFriendAction && kind == 0:
		joinListedRoom(sess, value)
	case action == joinFriendAction || action == spectateFriendAction:
		joinFriendGame(sess, value, kind, action)
	default:
		refuseFriendGame(sess, lobbyIDAt(value), roomJoinUnavailable)
	}
}

func joinFriendGame(sess *lobby.Session, value jamcodec.Message, kind uint64, action int64) {
	s := sess.Server
	id := lobbyIDAt(value)
	refuse := func(code uint64) { refuseFriendGame(sess, id, code) }
	pair := jamcodec.MessageAt(value, "+0x88")
	if kind != customLobbyType || jamcodec.UintAt(pair, "+0x0") != 0 || jamcodec.UintAt(pair, "+0x8") != 0 {
		refuse(roomJoinUnavailable)
		return
	}
	me := sess.Account()
	party := s.Social.RoomByID(uint64(id[0]))
	if party == nil || roomLobby(party.Custom) != id || !openPlayingRoom(party, me) {
		refuse(roomJoinUnavailable)
		return
	}
	ctx, cancel := hostContext(s)
	defer cancel()
	match := gamehost.MatchID(party.Custom.Match)
	hasFriend := slices.ContainsFunc(party.RoomMembers(), func(target *accounts.Account) bool {
		if !friendInMatch(s, me, target, party.Custom) {
			return false
		}
		p := playerIn(ctx, s, target.ID)
		return p != nil && p.Match == match
	})
	if !hasFriend {
		refuse(roomJoinUnavailable)
		return
	}
	section := services.SectionTeams
	if action == spectateFriendAction {
		player, err := s.Game.PlayerOf(ctx, me.ID)
		if err != nil || player != nil {
			refuse(roomJoinUnavailable)
			return
		}
		section = services.SectionSpectators
	}
	admitCustomRoom(sess, party, &section, refuse)
}

func refuseFriendGame(sess *lobby.Session, id gamehost.MatchID, code uint64) {
	s := sess.Server
	me := sess.Account()
	if s.MatchLobbies[me.ID] == (gamehost.MatchID{}) && roomParty(s, me) == nil {
		sess.Send(jamgroups.MatchLobby, lobbyLeft, lobbyLeftMessage(id))
	}
	sess.Send(jamgroups.Lobby, partyError, jamcodec.Message{"+0x78": code})
}

func openPlayingRoom(party *services.Party, viewer *accounts.Account) bool {
	return roomAcceptsPlayers(party.Custom) && mayFind(party, viewer)
}

func roomAcceptsPlayers(room *services.CustomRoom) bool {
	return room.Starting && room.Match != [2]int64{} && len(room.Returning) == 0
}

func friendInMatch(s *lobby.Server, viewer, target *accounts.Account, room *services.CustomRoom) bool {
	_, seated := room.Slots[target.ID]
	return seated && s.MatchLobbies[target.ID] == gamehost.MatchID(room.Match) &&
		viewer != target && !target.Virtual && s.Social.EffectiveStatus(target) != content.StatusOffline &&
		friendOf(viewer, target) && friendOf(target, viewer) &&
		!slices.Contains(viewer.Profile.Ignored, target.ID) && !slices.Contains(target.Profile.Ignored, viewer.ID)
}

func friendGameDescriptor(s *lobby.Server, viewer, target *accounts.Account) content.Message {
	party := roomParty(s, target)
	if party == nil || !openPlayingRoom(party, viewer) || !friendInMatch(s, viewer, target, party.Custom) ||
		roomParty(s, viewer) != nil || joinsWhileQueued(s, party.Custom, viewer) {
		return nil
	}
	room := party.Custom
	teamsFull, spectatorsFull := friendGameSectionsFull(room)
	if teamsFull && spectatorsFull {
		return nil
	}
	// The client echoes the default zero request pair, as it does for the listed room.
	return content.Message{
		"+0x18": jamcodec.Message{"+0x0": matchPair(roomLobby(room))},
		"+0x54": customLobbyType,
		"+0x55": teamsFull,
		"+0x56": spectatorsFull,
		"+0x58": true,
	}
}

func friendGameSectionsFull(room *services.CustomRoom) (teams, spectators bool) {
	_, spectatorSeat := room.FreeSlot(services.SectionSpectators, int(services.SectionSpectators))
	return freeTeamSeats(room) <= 0, !spectatorSeat
}

func roomFriendAvailability(party *services.Party) services.FriendGameAvailability {
	room := party.Custom
	if !roomAcceptsPlayers(room) {
		return services.FriendGameAvailability{}
	}
	teamsFull, spectatorsFull := friendGameSectionsFull(room)
	if teamsFull && spectatorsFull {
		return services.FriendGameAvailability{}
	}
	public, friendsOnly := roomAccess(room.Settings)
	next := services.FriendGameAvailability{
		Match: room.Match, Public: public, BlockQueued: blocksQueuedPlayers(room),
		TeamsFull: teamsFull, SpectatorsFull: spectatorsFull,
	}
	if friendsOnly {
		next.FriendsOnlyOwner = party.RoomOwner()
	}
	return next
}

func refreshRoomFriendAvailability(s *lobby.Server, party *services.Party) {
	room := party.Custom
	if room == nil || s.FriendGameDescriptor == nil {
		return
	}
	previous, next := room.FriendAvailability, roomFriendAvailability(party)
	if next == previous {
		return
	}
	room.FriendAvailability = next
	for _, member := range party.RoomMembers() {
		match := s.MatchLobbies[member.ID]
		if match != (gamehost.MatchID{}) && (match == gamehost.MatchID(previous.Match) || match == gamehost.MatchID(next.Match)) {
			s.NotifyFriendGame(member)
		}
	}
}
