// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"slices"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
	"openwatch/internal/tasks"
)

// Party invites and their answers, joining from the group finder, leader transfer, kicks and leaving.

const (
	maxPartySize = 6 // a team; a merge that would make a bigger party is not asked or done

	// mergeRequest is 20703 {+0x78 asking leader card, +0xE0 asking party}: displays a 20-second merge request.
	// Accept sends 22110 and decline/timeout sends 22111 with the asking group's party ID.
	mergeRequest = 20703
	// invitePopup is 20704 {inviter id, inviter card}: shows Accept (22108) and Decline (22109) with the inviter's ID.
	invitePopup = 20704
	// inviteCancelled is 20705 {+0x78 inviter id}: removes a pending 20704 invite from the invitee's list.
	inviteCancelled = 20705
	// suggestion is 20701 {+0x78 member card, +0xE0 target card}: sent to the leader when a non-inviting member sends
	// 22102; clicking Invite sends the leader's own 22102 for the target.
	suggestion = 20701
	// partyError is 20803 {+0x78 code}: displays the client's localized party error message for code.
	partyError        = 20803
	cannotJoinFull    = 5  // "You cannot join a full group" (07C/38FB).
	inviteFriendsOnly = 10 // "This player only receives group invites from friends."
	cannotSuggest     = 14 // "Unable to suggest the player for the group."

	partyInvitesFrom = "+0x6"
	partyOpenTo      = "+0x7"
	partyFriends     = 1
	partyOpen        = 2

	invitePlayer  = 22102
	joinGroup     = 22103
	inviteGroup   = 22104
	kick          = 22105
	makeLeader    = 22106
	leaveParty    = 22107
	acceptInvite  = 22108
	declineInvite = 22109
	mergeAccept   = 22110
	mergeDecline  = 22111
)

func registerParty(s *lobby.Server) {
	r := s.Router
	r.AddFanOut(jamgroups.PartyOut, invitePlayer, invite)
	r.AddFanOut(jamgroups.PartyOut, acceptInvite, acceptInvitation)
	r.AddFanOut(jamgroups.PartyOut, declineInvite, declineInvitation)
	r.AddFanOut(jamgroups.PartyOut, joinGroup, joinGroupRequest)
	r.AddFanOut(jamgroups.PartyOut, inviteGroup, inviteListedGroup)
	r.AddFanOut(jamgroups.PartyOut, mergeAccept, acceptMerge)
	r.Add(jamgroups.PartyOut, mergeDecline, declineMerge)
	r.AddFanOut(jamgroups.PartyOut, makeLeader, handOverParty)
	r.AddFanOut(jamgroups.PartyOut, kick, kickMember)
	r.AddFanOut(jamgroups.PartyOut, leaveParty, leaveHandler)
}

// accountAt is the account whose id a party message carries at +0x78.
func accountAt(s *lobby.Server, value jamcodec.Message) *accounts.Account {
	account, _ := s.Accounts.ByID(jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0"))
	return account
}

// accountPartyAt returns the player at +0x78 and that player's party, if any.
func accountPartyAt(s *lobby.Server, value jamcodec.Message) (*accounts.Account, *services.Party) {
	player := accountAt(s, value)
	if player == nil {
		return nil, nil
	}
	return player, s.Social.PartyIfAny(player)
}

func mergeRequestMessage(social *services.Social, leader *accounts.Account, group *services.Party) content.Message {
	return content.Message{"+0x78": social.PlayerRecord(leader), "+0xE0": social.Group(group)}
}

func invite(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	social := s.Social
	target := accountAt(s, value)
	if target == nil || target == sess.Account() {
		sess.Logf("[<<<] Party invite for an unknown player")
		return
	}
	mine := social.PartyOf(sess.Account())
	if !social.MayInvite(mine, sess.Account()) {
		suggest(sess, mine, target)
		return
	}
	block, _ := target.Profile.Settings[socialBlock].(jamcodec.Message)
	if jamcodec.UintAt(block, partyInvitesFrom) == invitesFromFriends && !friendOf(target, sess.Account()) {
		sess.Send(jamgroups.Lobby, partyError, content.Message{"+0x78": inviteFriendsOnly})
		sess.Logf("[<<<] Party invite -> %s refused by invite privacy", target.Name)
		return
	}
	party := social.Invite(sess.Account(), target)
	sess.Logf("[<<<] Party invite -> %s", target.Name)
	if target.Virtual { // the bot accepts at once
		endPartySearch(sess, party)
		social.Join(target, party)
		if party.Listing != nil {
			// Players pick their group slot (52203); a member without one shows the group finder icon on their
			// party tile, so the bot takes a free slot itself.
			social.TakeFreeSlot(party, target)
		}
		s.NotifyParty(party)
		if sess.Profile().BotChat {
			sess.Send(jamgroups.ChatIn, 20400, services.ServerLine("Bot joined the group."))
		}
		return
	}
	if recipient := s.SessionOf(target.ID); recipient != nil {
		inviter := social.PlayerRecord(sess.Account())
		recipient.Send(jamgroups.Party, invitePopup, content.Message{"+0x78": inviter["+0x0"], "+0x88": inviter})
	}
	// The party panel shows the invitee as a pending tile until the answer or the timeout.
	s.NotifyParty(party)
	expireLater(sess, party, party.InviteFor(target))
}

func suggest(sess *lobby.Session, party *services.Party, target *accounts.Account) {
	social := sess.Server.Social
	leader := sess.Server.SessionOf(party.Leader.ID)
	if leader == nil {
		sess.Send(jamgroups.Lobby, partyError, content.Message{"+0x78": cannotSuggest})
		sess.Logf("[<<<] Party invite -> %s: not suggested, %s is offline", target.Name, party.Leader.Name)
		return
	}
	leader.Send(jamgroups.Party, suggestion,
		content.Message{"+0x78": social.PlayerRecord(sess.Account()), "+0xE0": social.PlayerRecord(target)})
	sess.Logf("[<<<] Party invite -> %s, suggested to %s (no member invites)", target.Name, party.Leader.Name)
}

// inviteWait is how long an invite waits for an answer; a test shortens it.
var inviteWait = services.InviteWait

// expireLater drops an invite nobody answers. It runs on a timer, so it takes the state lock like a handler. A panic
// in it is logged and ends only that timer's work.
func expireLater(sess *lobby.Session, party *services.Party, pending *services.Invite) {
	if pending == nil {
		return
	}
	s := sess.Server
	time.AfterFunc(inviteWait, func() {
		tasks.Contain(sess, "the party invite timer", func() {
			s.LockState()
			defer s.UnlockState()
			if s.Social.ExpireInvite(party, pending) {
				s.NotifyParty(party)
				sess.Logf("[<<<] %s did not answer the party invite in time", pending.Invitee.Name)
			}
		})
	})
}

// acceptInvitation is Accept on the invite popup: join the inviter's party.
func acceptInvitation(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	inviter, party := accountPartyAt(s, value)
	if party == nil || party.InviteFor(sess.Account()) == nil {
		sess.Logf("[<<<] Invite accepted without an invite")
		return
	}
	joinParty(sess, party)
	sess.Logf("[<<<] Joined %s's party", inviter.Name)
}

// joinParty puts the player in the party (Accept or Join) and sends the rooms what changed. As retail's, the player
// goes where its new group is (game check 2026-11-22): out of the room it was in, without the guest's place
// Social.Leave keeps for it in the room's match, and out of a match its group does not play (leaveForGroup); into the
// group's room, if any, and that room's running match once its game is out of the old one (joinRunningMatch, GameLeft).
// A group whose leader is a guest of the player's room is in that room: the player stays in it as a guest. A player who
// stays in the same room is not sent the room again: the client takes it as a new room and leaves its game for the
// room's lobby.
func joinParty(sess *lobby.Session, party *services.Party) {
	s := sess.Server
	me := sess.Account()
	old, oldRoom := s.Social.PartyIfAny(me), roomParty(s, me)
	stays := oldRoom != nil && oldRoom != party && roomParty(s, party.Leader) == oldRoom
	var inRoom *services.CustomRoom // oldRoom's room, which a handover takes away from oldRoom
	var before []*accounts.Account  // its players
	var seat services.CustomSlot
	seated := false
	if oldRoom != nil {
		inRoom, before = oldRoom.Custom, oldRoom.RoomMembers()
		seat, seated = inRoom.Slots[me.ID]
	}
	if old != party {
		endPartySearch(sess, old)
		endPartySearch(sess, party)
	}
	s.Social.Join(me, party)
	if old != nil && old != party {
		s.NotifyParty(old)
	}
	if stays {
		// A member who left the room's party in its lobby had no place kept: it keeps the one it had. A room left with no
		// member goes with its owner to the group it joined, not to the first guest's.
		if seated {
			inRoom.Slots[me.ID] = seat
		}
		inRoom.AddGuest(me)
		s.Social.HandOverRoomTo(oldRoom, party)
		roomLeft(s, oldRoom, sess)
	} else if oldRoom != nil && oldRoom != party {
		oldRoom.Custom.RemoveGuest(me)
		roomLeft(s, oldRoom, sess)
	}
	leaveForGroup(s, me, party)
	s.NotifyParty(party)
	if party.Custom != nil && party.Custom == inRoom {
		// The room came with the player: the group's members who were not in it are sent it.
		if !roomHandedOver(s, party, before) {
			roomJoined(s, party)
		}
		return
	}
	roomJoined(s, party, sess)
}

// leaveForGroup takes a player who joined a group out of the match it plays, unless the group's room or its leader plays
// that match too.
func leaveForGroup(s *lobby.Server, me *accounts.Account, party *services.Party) {
	if s.Game == nil {
		return
	}
	ctx, cancel := hostContext(s)
	defer cancel()
	p := playerIn(ctx, s, me.ID)
	if p == nil || party.Custom != nil && [2]int64(p.Match) == party.Custom.Match {
		return
	}
	if leader := playerIn(ctx, s, party.Leader.ID); leader != nil && leader.Match == p.Match {
		return
	}
	_, _ = s.Game.TakeOut(ctx, me.ID, p.Match, "joined a group: it goes where the group is") // the result is only for the log
}

// declineInvitation is Decline on the invite popup: drop the invite and its pending tile.
func declineInvitation(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	inviter, party := accountPartyAt(s, value)
	if party != nil && s.Social.CancelInvite(party, sess.Account()) != nil {
		s.NotifyParty(party)
		sess.Logf("[<<<] Declined %s's invite", inviter.Name)
	}
}

// joinGroupRequest uses +0x98 to select the listed group ID or the player ID.
func joinGroupRequest(sess *lobby.Session, value jamcodec.Message) {
	if value["+0x98"] == true {
		joinListedGroup(sess, value)
		return
	}
	target, group := accountPartyAt(sess.Server, value)
	me := sess.Account()
	if group == nil {
		groupJoinUnavailable(sess)
		return
	}
	if group.HasMember(me) {
		return
	}
	leader := group.Leader
	block, _ := leader.Profile.Settings[socialBlock].(jamcodec.Message)
	openTo := jamcodec.UintAt(block, partyOpenTo)
	if openTo != partyOpen && (openTo != partyFriends || !friendOf(leader, me)) {
		sess.Logf("[group] Join refused by %s's group privacy", leader.Name)
		groupJoinUnavailable(sess)
		return
	}
	if len(group.Members) >= maxPartySize {
		sess.Send(jamgroups.Lobby, partyError, jamcodec.Message{"+0x78": cannotJoinFull})
		return
	}
	if !services.CanJoin(group, me) {
		sess.Logf("[group] Join refused: outside %s's group endorsement or rating limits", leader.Name)
		groupJoinUnavailable(sess)
		return
	}
	joinParty(sess, group)
	sess.Logf("[group] Joined %s's group through %s", leader.Name, target.Name)
}

// joinListedGroup handles Join from the group finder.
func joinListedGroup(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	group := s.Social.PartyByID(jamcodec.MessageAt(value, "+0x88"))
	if group == nil || group.Listing == nil || !group.Searching {
		sess.Logf("[<<<] Join for a group that is not looking for players")
		groupJoinUnavailable(sess)
		return
	}
	if !services.CanJoin(group, sess.Account()) {
		sess.Logf("[group] Join refused: outside %s's group endorsement or rating limits", group.Leader.Name)
		groupJoinUnavailable(sess)
		return
	}
	joinParty(sess, group)
	sess.Logf("[group] Joined %s's group from the group finder", group.Leader.Name)
}

func groupJoinUnavailable(sess *lobby.Session) {
	sess.Send(jamgroups.ChatIn, 20400, services.SystemLine("Could not join the group."))
}

// inviteListedGroup handles Invite Group in the group finder: a searching group can ask another listed group to merge.
// Bot groups accept immediately; player leaders receive a 20703 merge request.
func inviteListedGroup(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	social := s.Social
	target := social.PartyByID(jamcodec.MessageAt(value, "+0x88"))
	party := social.PartyOf(sess.Account())
	if target == nil || target == party {
		sess.Logf("[<<<] Invite group for an unknown group")
		return
	}
	if len(party.Members)+len(target.Members) > maxPartySize {
		sess.Logf("[group] Invite group -> %s's group does not fit", target.Leader.Name)
		return
	}
	if !social.MayInvite(party, sess.Account()) {
		sess.Logf("[group] Invite group -> %s's group refused: only the leader invites", target.Leader.Name)
		return
	}
	if !slices.ContainsFunc(target.Members, func(m *accounts.Account) bool { return !m.Virtual }) {
		endPartySearch(sess, target)
		endPartySearch(sess, party)
		social.MergeInto(target, party)
		s.NotifyParty(party)
		s.NotifyWatchers(target) // left empty, so closed
		sess.Logf("[group] Invite group: %s's group joined", target.Leader.Name)
		return
	}
	leader := s.SessionOf(target.Leader.ID)
	if leader == nil {
		sess.Logf("[group] Invite group -> %s is offline", target.Leader.Name)
		return
	}
	party.MergeInvites[target.Leader.ID] = true
	leader.Send(jamgroups.Party, mergeRequest, mergeRequestMessage(social, sess.Account(), party))
	sess.Logf("[group] Invite group -> asked %s to merge", target.Leader.Name)
}

// acceptMerge is Yes on "X wants to merge groups": the player's party moves into X's group.
func acceptMerge(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	social := s.Social
	group := social.PartyByID(jamcodec.MessageAt(value, "+0x78"))
	me := sess.Account().ID
	if group == nil || !group.MergeInvites[me] {
		sess.Logf("[group] Merge accepted without a request")
		return
	}
	delete(group.MergeInvites, me)
	mine := social.PartyOf(sess.Account())
	if mine == group || len(mine.Members)+len(group.Members) > maxPartySize {
		sess.Logf("[group] Merge into %s's group no longer fits", group.Leader.Name)
		return
	}
	endPartySearch(sess, mine)
	endPartySearch(sess, group)
	social.MergeInto(mine, group)
	s.NotifyParty(group)
	s.NotifyWatchers(mine) // left empty, so closed
	sess.Logf("[group] Merged into %s's group", group.Leader.Name)
}

func declineMerge(sess *lobby.Session, value jamcodec.Message) {
	group := sess.Server.Social.PartyByID(jamcodec.MessageAt(value, "+0x78"))
	name := "unknown group"
	if group != nil {
		delete(group.MergeInvites, sess.Account().ID)
		name = group.Leader.Name
	}
	sess.Logf("[group] Merge declined (%s)", name)
}

// handOverParty is the leader giving the party to another member (+0x78). The 20700 leader flag (+0xE2) goes to
// the first member, so the new leader moves to the front.
func handOverParty(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	party := s.Social.PartyOf(sess.Account())
	target := accountAt(s, value)
	if party.Leader != sess.Account() || target == sess.Account() || !party.HasMember(target) {
		return
	}
	party.Members = slices.DeleteFunc(party.Members, func(m *accounts.Account) bool { return m == target })
	party.Members = slices.Insert(party.Members, 0, target)
	party.Leader = target
	s.NotifyParty(party)
	sess.Logf("[<<<] %s is now the group leader", target.Name)
}

// kickMember removes a party member or cancels a pending invite when the leader clicks Remove on a pending tile.
func kickMember(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	social := s.Social
	party := social.PartyOf(sess.Account())
	target := accountAt(s, value)
	if target == nil || party.Leader != sess.Account() {
		return
	}
	if pending := social.CancelInvite(party, target); pending != nil {
		s.NotifyParty(party)
		if recipient := s.SessionOf(target.ID); recipient != nil {
			recipient.Send(jamgroups.Party, inviteCancelled, content.Message{"+0x78": jamcodec.ID16(pending.Inviter.ID)})
		}
		sess.Logf("[<<<] Cancelled the party invite to %s", target.Name)
		return
	}
	if !party.HasMember(target) {
		sess.Logf("[<<<] Kick for a player not in the group")
		return
	}
	endPartySearch(sess, party)
	social.Leave(target)
	s.NotifyParty(party)
	kicked := s.SessionOf(target.ID)
	roomLeft(s, party, kicked)
	if kicked != nil {
		kicked.SendAll(kicked.PartyMessages())
	}
	sess.Logf("[<<<] Kicked %s", target.Name)
}

func leaveHandler(sess *lobby.Session, _ jamcodec.Message) {
	s := sess.Server
	endPartySearch(sess, s.Social.PartyIfAny(sess.Account()))
	if party := s.Social.Leave(sess.Account()); party != nil {
		s.NotifyParty(party)
		roomLeft(s, party, sess)
	}
	sess.SendAll(sess.PartyMessages())
	sess.Logf("[<<<] Left the party")
}

// SendMergeRequest has the bot ask the player to merge into the bot's group (20703). It reports false when the
// player is not connected. The caller holds the state lock.
func SendMergeRequest(s *lobby.Server, player *accounts.Account, group *services.Party) bool {
	sess := s.SessionOf(player.ID)
	if sess == nil {
		return false
	}
	return sess.Send(jamgroups.Party, mergeRequest, mergeRequestMessage(s.Social, s.Accounts.Bot, group))
}
