// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"slices"
	"strings"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
)

// Open Custom Game To is stored in three flags under room settings +0xD8: +0x4D (Everyone), +0x4A (Friends Only),
// and none (Invite Only). New rooms default to Everyone. The server enforces visibility and joins accordingly.
const (
	openToEveryone = "+0x4D"
	openToFriends  = "+0x4A"
)

// mayFind reports whether the account may see the room in the game browser and join it: its members and invited
// players always, anyone else as Open Custom Game To says.
func mayFind(party *services.Party, a *accounts.Account) bool {
	room := party.Custom
	if party.HasMember(a) || slices.Contains(room.Guests, a) || room.Invited[a.ID] {
		return true
	}
	everyone, friends := roomAccess(room.Settings)
	return everyone || friends && friendOf(party.RoomOwner(), a)
}

func roomAccess(settings jamcodec.Message) (everyone, friends bool) {
	flags := jamcodec.MessageAt(settings, "+0xD8")
	everyone = flags == nil || flags[openToEveryone] == true
	return everyone, !everyone && flags[openToFriends] == true
}

// privacyText formats the room's Open Custom Game To setting for logging.
func privacyText(settings jamcodec.Message) string {
	flags := jamcodec.MessageAt(settings, "+0xD8")
	switch {
	case flags == nil:
		return "no flags"
	case flags[openToEveryone] == true:
		return "Everyone"
	case flags[openToFriends] == true:
		return "Friends Only"
	}
	return "Invite Only"
}

// keepRoomPrivacy copies the room's current privacy flags (+0xD8) onto an incoming 40802 settings upload so
// autosaves, saves, and shares cannot overwrite the owner's 24008 privacy selection.
func keepRoomPrivacy(settings, from jamcodec.Message) {
	flags, kept := jamcodec.MessageAt(settings, "+0xD8"), jamcodec.MessageAt(from, "+0xD8")
	if flags == nil || kept == nil {
		return
	}
	for _, f := range []string{openToEveryone, "+0x49", openToFriends} {
		if v, ok := kept[f]; ok {
			flags[f] = v
		}
	}
}

// allowQueuedField is CGOptions.allowSkirmishers ("Allow Players Who Are In Queue") at +0x1EE.
const allowQueuedField = "+0x1EE"

// minimumLatencyField is CGOptions.minimumLatencyNS ("Minimum Latency") in nanoseconds at +0x1C8.
const minimumLatencyField = "+0x1C8"

// joinsWhileQueued reports whether a player whose party searches a queue (in a role check or in the matchmaker's
// queue) is refused the room: the room's Allow Players Who Are In Queue is off. A room whose settings never had the
// flag lets the player in, as before the flag was known.
func joinsWhileQueued(s *lobby.Server, room *services.CustomRoom, a *accounts.Account) bool {
	if !blocksQueuedPlayers(room) {
		return false
	}
	party := s.Social.PartyIfAny(a)
	if party == nil {
		return false
	}
	if party.Queue != nil {
		return true
	}
	mm, ok := s.Matchmaker.(*matchmaker.Matchmaker)
	return ok && mm.PartyQueued(party)
}

func blocksQueuedPlayers(room *services.CustomRoom) bool {
	on, set := room.Settings[allowQueuedField].(bool)
	return set && !on
}

// friendOf reports whether a is in p's friends list.
func friendOf(p, a *accounts.Account) bool {
	return slices.ContainsFunc(p.Profile.Friends, func(name string) bool { return strings.EqualFold(name, a.Name) })
}

// Room invite permissions follow the players' Social options: Custom Game Members Can Invite
// (content.CustomGameMembersCanInviteKey) and Receive Custom Game Invites From (Social block byte +0xE: 0 Everyone,
// 1 Friends).
const (
	socialBlock       = "+0x10D"
	customInvitesFrom = "+0xE"
	// invitesFromFriends is the second choice, INFERRED as Friends: its label 0x2985 is the second choice of Receive
	// Group Invites From too, and of the player's Open Custom Game To, whose second choice is Friends Only. 0, the
	// schema's default, is then Everyone.
	invitesFromFriends = 1
)

// membersMayInviteToRoom reports whether the room owner's Custom Game Members Can Invite is on. Never saved, it is taken
// as on: the one profile that saved it saved 0 when the option was changed in game.
func membersMayInviteToRoom(owner *accounts.Account) bool {
	v, saved := content.SavedValue(owner.Profile, content.CustomGameMembersCanInviteKey)
	return !saved || v != 0
}

// takesRoomInvite reports whether the target's Receive Custom Game Invites From lets the inviter's invite through.
func takesRoomInvite(target, inviter *accounts.Account) bool {
	block, _ := target.Profile.Settings[socialBlock].(jamcodec.Message)
	return jamcodec.UintAt(block, customInvitesFrom) != invitesFromFriends || friendOf(target, inviter)
}
