// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"slices"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
	"openwatch/internal/tasks"
)

// A custom game room follows its party: a player who joins the party (an invite, the group finder) joins the room,
// and one who leaves the party leaves the room. services.Social seats and unseats them; these send the clients what
// changed.

// roomJoined sends players who joined a party with a room that room, the way Create sends it to the members it had,
// and shows everyone the new roster. A nil player is skipped.
func roomJoined(s *lobby.Server, party *services.Party, joined ...*lobby.Session) {
	if party.Custom == nil || party.Custom.Settings == nil {
		return
	}
	room := party.Custom
	joined = slices.DeleteFunc(joined, func(sess *lobby.Session) bool { return sess == nil })
	if len(joined) > 0 {
		packet, err := s.Schemas.Empty(jamgroups.CustomGames, roomCreatedID)
		if err != nil {
			joined[0].Warnf("[custom] Cannot send the room: %v", err)
			return
		}
		for _, sess := range joined {
			sendRoomContext(sess, room)
			sess.Send(jamgroups.CustomGames, roomCreatedID, roomCreatedMessage(party, packet))
			sess.Logf("[custom] Joined the room of %s's party", party.Leader.Name)
		}
	}
	sendSettingsSnapshot(s, party, roomMaps(room), roomModes(room), false)
	publishActiveRoom(s, party)
	publishRoom(s, party)
	for _, sess := range joined {
		s.NotifyFriendGame(sess.Account())
		sess.RefreshFriendGames()
		joinRunningMatch(s, party, sess)
	}
}

// roomHandedOver finishes a handover of a room to the owner's group (Social.HandOverRoom, HandOverRoomTo); before are
// the room's players before it. It reports whether it sent the roster to the room.
func roomHandedOver(s *lobby.Server, owner *services.Party, before []*accounts.Account) bool {
	joined := newInRoom(s, owner, before)
	for _, sess := range joined {
		if other := s.Social.GuestRoom(sess.Account()); other != nil && other != owner {
			leaveRoomMatch(s, other.Custom, sess.Account().ID, "its group was handed another room")
			guestLeft(s, other, sess)
		}
	}
	if len(joined) == 0 {
		return false
	}
	roomJoined(s, owner, joined...)
	return true
}

// newInRoom are the sessions of the party's room players who are not among those it had before: the members of a group
// a room was handed to who never joined the room.
func newInRoom(s *lobby.Server, party *services.Party, before []*accounts.Account) []*lobby.Session {
	var out []*lobby.Session
	for _, a := range party.RoomMembers() {
		if !a.Virtual && !slices.Contains(before, a) {
			if sess := s.SessionOf(a.ID); sess != nil {
				out = append(out, sess)
			}
		}
	}
	return out
}

// joinRunningMatch puts a player who joined a room while its match is on in that match, after the room's lobby showed
// for joinDelay as retail's did.
func joinRunningMatch(s *lobby.Server, party *services.Party, joined *lobby.Session) {
	room := party.Custom
	mm, ok := s.Matchmaker.(*matchmaker.Matchmaker)
	if !ok || !room.Starting || room.Match == [2]int64{} || !roomPlaying(s, party) {
		return
	}
	join := func() {
		if party.Custom != room || room.Match == [2]int64{} || !slices.Contains(party.RoomMembers(), joined.Account()) {
			return // the room moved on, or the player left it while it waited (its queue's match was found)
		}
		ctx, cancel := hostContext(s)
		p := playerIn(ctx, s, joined.Account().ID)
		cancel()
		switch {
		case p != nil && [2]int64(p.Match) == room.Match:
			return // in the room's match already: joining again would add the account twice
		case p != nil:
			return // still in another match: a handoff at its leave goes unanswered, so GameLeft joins it once it is out
		}
		if err := mm.JoinCustom(party, joined.Account().ID, gamehost.MatchID(room.Match)); err != nil {
			joined.Logf("[custom] Cannot join the room's match: %v", err)
		}
	}
	if s.RoomJoinDelay == 0 {
		join()
		return
	}
	time.AfterFunc(s.RoomJoinDelay, func() {
		s.LockState()
		defer s.UnlockState()
		tasks.Contain(joined, "the custom game join", join)
	})
}

// roomLeft closes the room on the client of a player who left a party with a room, and shows the members left the
// new roster.
func roomLeft(s *lobby.Server, party *services.Party, left *lobby.Session) {
	if party.Custom == nil {
		return
	}
	if left != nil && !slices.Contains(party.Custom.Guests, left.Account()) { // a guest now stays in the room (Social.Leave)
		left.Send(jamgroups.CustomGames, roomClosedID, jamcodec.Message{})
		left.Send(jamgroups.MatchLobby, lobbyLeft, lobbyLeftMessage(roomLobby(party.Custom)))
	}
	// A room whose party is gone passes to a guest's party, so that it stays listed and someone owns it; that party's
	// members who were not in the room are sent it.
	before := party.RoomMembers()
	if left != nil {
		before = append(before, left.Account())
	}
	sent := false
	if owner := s.Social.HandOverRoom(party); owner != party {
		s.NotifyParty(owner)
		party = owner
		sent = roomHandedOver(s, party, before)
	}
	if !sent && len(party.RoomMembers()) > 0 {
		publishRoom(s, party)
	}
	if left != nil {
		s.NotifyFriendGame(left.Account())
		if roomParty(s, left.Account()) == nil {
			left.RefreshFriendGames()
		}
	}
}

// roomLobby is the room's id as the match lobby messages carry it.
func roomLobby(room *services.CustomRoom) gamehost.MatchID {
	return gamehost.MatchID{int64(room.ID[0]), int64(room.ID[1])}
}

// sendRoom sends a message to everyone in the party's room: its members and its guests.
func sendRoom(s *lobby.Server, party *services.Party, crc, id uint32, value jamcodec.Message, skip uint64) {
	for _, a := range party.RoomMembers() {
		if a.ID == skip {
			continue
		}
		if player := s.SessionOf(a.ID); player != nil {
			player.Send(crc, id, value)
		}
	}
}

func roomSessions(s *lobby.Server, party *services.Party) []*lobby.Session {
	members := party.RoomMembers()
	players := make([]*lobby.Session, 0, len(members))
	for _, a := range members {
		if player := s.SessionOf(a.ID); player != nil {
			players = append(players, player)
		}
	}
	return players
}

// roomParty is the party whose custom game room the account is in, as a member or a guest; nil when it is in none.
func roomParty(s *lobby.Server, a *accounts.Account) *services.Party {
	if party := s.Social.PartyIfAny(a); party != nil && party.Custom != nil {
		return party
	}
	return s.Social.GuestRoom(a)
}

// guestLeft takes a guest out of the room: the guest's client closes the room and the others see the roster without
// them.
func guestLeft(s *lobby.Server, party *services.Party, sess *lobby.Session) {
	if !party.Custom.RemoveGuest(sess.Account()) {
		return
	}
	sess.Send(jamgroups.CustomGames, roomClosedID, jamcodec.Message{})
	sess.Send(jamgroups.MatchLobby, lobbyLeft, lobbyLeftMessage(roomLobby(party.Custom)))
	publishRoom(s, party)
	s.NotifyFriendGame(sess.Account())
	sess.RefreshFriendGames()
	sess.Logf("[custom] Left %s's room", party.Leader.Name)
}

// Custom game invites: Invite sends 24001 per selected friend or typed name; 23302 displays the invite and stores its
// room ID on the client; Accept replies with 24006 and Decline with 24007.
const (
	// roomInviteRequest is 24001 {+0x78 account id16, +0x88 typed name, +0xB0 u8, +0xB4 the screen's kind, +0xB8 i8,
	// +0xB9 flag}: the account is zero for a typed name.
	roomInviteRequest = 24001
	roomInviteAccept  = 24006 // {+0x78 room id}
	roomInviteDecline = 24007 // {+0x78 room id}
	roomInvite        = 23302 // {+0x78 the inviter's card, +0xE0 room id}
	// roomInviteWithdrawn is 23303 {+0x78 room id}: clears the client's pending invite if it matches that room ID.
	roomInviteWithdrawn = 23303
)

// withdrawRoomInvites tells every invited player who is online and not in the room that its invite is gone: a room
// that closed leaves no invite on a client to accept.
func withdrawRoomInvites(s *lobby.Server, party *services.Party) {
	room := party.Custom
	for id := range room.Invited {
		target, err := s.Accounts.ByID(id)
		if err != nil || slices.Contains(party.RoomMembers(), target) {
			continue
		}
		if player := s.SessionOf(id); player != nil {
			player.Send(jamgroups.CustomGames, roomInviteWithdrawn, jamcodec.Message{
				"+0x78": jamcodec.Message{"+0x0": []any{room.ID[0], room.ID[1]}},
			})
		}
	}
}

// inviteToRoom sends a player in a room's invite to the player it names. The room keeps the invite, which lets the
// player join whatever Open Custom Game To says (mayFind): Accept joins the room by its id, as the game browser's Join
// does.
func inviteToRoom(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	party := roomParty(s, sess.Account())
	if party == nil || party.Custom.Settings == nil {
		sess.Logf("[custom] Invite refused: the player is in no room")
		return
	}
	if owner := party.RoomOwner(); sess.Account() != owner && !membersMayInviteToRoom(owner) {
		sess.Logf("[custom] Invite refused: %s's Custom Game Members Can Invite is off", owner.Name)
		return
	}
	target := accountAt(s, value)
	if target == nil {
		var err error
		if target, err = s.Accounts.ByBattleTag(jamcodec.StringAt(value, "+0x88")); err != nil {
			sess.Warnf("[custom] Invite: cannot look up the player: %v", err)
			return
		}
	}
	if target == nil || slices.Contains(party.RoomMembers(), target) {
		sess.Logf("[custom] Invite refused: no such player, or one in the room")
		return
	}
	if !takesRoomInvite(target, sess.Account()) {
		sess.Logf("[custom] Invite for %s not sent: they take custom game invites from friends only", target.Name)
		return
	}
	recipient := s.SessionOf(target.ID)
	if recipient == nil {
		sess.Logf("[custom] Invite for %s, who is not online", target.Name)
		return
	}
	room := party.Custom
	if room.Invited == nil {
		room.Invited = map[uint64]bool{}
	}
	room.Invited[target.ID] = true
	recipient.Send(jamgroups.CustomGames, roomInvite, jamcodec.Message{
		"+0x78": s.Social.PlayerRecord(sess.Account()),
		"+0xE0": jamcodec.Message{"+0x0": []any{room.ID[0], room.ID[1]}},
	})
	for _, member := range party.RoomMembers() {
		recipient.UpdateFriendGame(member)
	}
	sess.Logf("[custom] Invited %s to %s's room", target.Name, party.Leader.Name)
}

// declineRoomInvite is Decline: the client forgets the invite itself, and the room forgets it too.
func declineRoomInvite(sess *lobby.Session, value jamcodec.Message) {
	pair := jamcodec.ListAt(jamcodec.MessageAt(value, "+0x78"), "+0x0")
	if len(pair) == 2 {
		if low, ok := jamcodec.Uint(pair[0]); ok {
			if party := sess.Server.Social.RoomByID(low); party != nil && party.Custom.Invited[sess.Account().ID] {
				delete(party.Custom.Invited, sess.Account().ID)
				for _, member := range party.RoomMembers() {
					sess.UpdateFriendGame(member)
				}
			}
		}
	}
	sess.Logf("[custom] Declined the invite to room %v", pair)
}
