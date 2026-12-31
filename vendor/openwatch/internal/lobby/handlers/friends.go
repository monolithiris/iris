// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"

	"slices"
	"strings"

	"openwatch/internal/game/guidname"
)

// Friends: requests by BattleTag, accepting or declining them, and removing a friend.

const (
	sendRequest   = 27000 // {token, 1, BattleTag, message}; answered by 27110
	answerRequest = 27001 // {token, inviter id, 0 = accept}; answered by 27111 ("Invitation accepted!")
	removeFriend  = 27002 // {token, friend id}; answered by 27112 ("Friend removed")
	setStatus     = 27011 // {status}: the status dropdown, 1 online, 2 away, 3 busy, 4 appear offline
	// Changes to the friends list go one at a time. A whole list (27100) makes the client take every online
	// friend as just come online and announce each again.
	friendAdded     = 27105 // {friend entry}
	friendRemoved   = 27106 // {friend id}
	requestReceived = 27107 // {request}: unlike the list (27100), it shows the "friend request" banner
	requestRemoved  = 27108 // {inviter id}: takes a request off the list
	presence        = 27113 // {records}: Battle.net presence, the player's own or a friend's
	requestResult   = 27110 // {token, text, 0}: the client shows the text
	answered        = 27111
	removed         = 27112
	ok, failed      = 0, 1
)

// requestText is the text (07C) the client shows for a friend request's outcome.
func requestText(outcome string) uint64 {
	switch outcome {
	case services.RequestSent, services.RequestPending, services.RequestAdded:
		return guidname.TextSent
	case services.RequestAlready:
		return guidname.TextAlreadyFriends
	}
	return guidname.TextBadName
}

func registerFriends(s *lobby.Server) {
	s.FriendGameDescriptor = friendGameDescriptor
	r := s.Router
	r.AddFanOut(jamgroups.FriendsOut, sendRequest, sendFriendRequest)
	r.AddFanOut(jamgroups.FriendsOut, answerRequest, answerFriendRequest)
	r.AddFanOut(jamgroups.FriendsOut, removeFriend, removeFriendHandler)
	r.Add(jamgroups.FriendsOut, 27007, addIgnore)
	r.Add(jamgroups.FriendsOut, 27008, removeIgnore)
	r.Add(jamgroups.FriendsOut, 27009, reportPlayer)
	r.AddFanOut(jamgroups.FriendsOut, setStatus, setStatusHandler)
	r.Add(jamgroups.FriendsOut, presenceLabelsRequest, friendPresenceLabels)
}

func sendFriendRequest(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	tag := strings.TrimSpace(jamcodec.StringAt(value, "+0x88"))
	target, outcome, err := s.Social.RequestFriend(sess.Account(), tag)
	if err != nil {
		sess.Warnf("[!] Friend request failed: %v", err)
		return
	}
	token := jamcodec.UintAt(value, "+0x78")
	sess.Logf("[friends] Request %d to %q: %s", token, tag, outcome)
	sess.Send(jamgroups.Friends, requestResult, content.Message{"+0x78": token, "+0x80": requestText(outcome), "+0x88": 0})
	switch outcome {
	case services.RequestSent:
		if recipient := s.SessionOf(target.ID); recipient != nil {
			recipient.Send(jamgroups.Friends, requestReceived, content.Message{"+0x78": services.RequestRecord(target, sess.Account())})
		}
	case services.RequestAdded:
		if !target.Virtual {
			sess.Send(jamgroups.Friends, requestRemoved, content.Message{"+0x78": jamcodec.ID16(target.ID)})
		}
		befriend(sess, target)
	}
}

func answerFriendRequest(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	inviter, _ := s.Accounts.ByID(jamcodec.UintAt(jamcodec.MessageAt(value, "+0x80"), "+0x0"))
	accept := jamcodec.UintAt(value, "+0x90") == 0
	token := jamcodec.UintAt(value, "+0x78")
	if inviter == nil || inviter.Virtual || !slices.Contains(sess.Profile().FriendRequests, inviter.Name) {
		sess.Send(jamgroups.Friends, answered, content.Message{"+0x78": token, "+0x80": failed})
		sess.Logf("[friends] Answer to an unknown request")
		return
	}
	var err error
	if accept {
		err = s.Social.AcceptFriend(sess.Account(), inviter)
	} else {
		err = s.Social.DeclineFriend(sess.Account(), inviter)
	}
	if err != nil {
		sess.Warnf("[!] Could not save the friends: %v", err)
	}
	sess.Send(jamgroups.Friends, answered, content.Message{"+0x78": token, "+0x80": ok})
	sess.Send(jamgroups.Friends, requestRemoved, content.Message{"+0x78": jamcodec.ID16(inviter.ID)})
	if accept {
		sess.Logf("[friends] Accepted %s", inviter.Name)
		befriend(sess, inviter)
	} else {
		sess.Logf("[friends] Declined %s", inviter.Name)
	}
}

func removeFriendHandler(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	friend, _ := s.Accounts.ByID(jamcodec.UintAt(jamcodec.MessageAt(value, "+0x80"), "+0x0"))
	token := jamcodec.UintAt(value, "+0x78")
	if friend == nil || !isFriend(s, sess.Account(), friend) {
		sess.Send(jamgroups.Friends, removed, content.Message{"+0x78": token, "+0x80": failed})
		return
	}
	if err := s.Social.RemoveFriend(sess.Account(), friend); err != nil {
		sess.Warnf("[!] Could not save the friends: %v", err)
	}
	sess.Send(jamgroups.Friends, removed, content.Message{"+0x78": token, "+0x80": ok})
	sess.Send(jamgroups.Friends, friendRemoved, content.Message{"+0x78": jamcodec.ID16(friend.ID)})
	sess.UpdateFriendGame(friend)
	if other := s.SessionOf(friend.ID); other != nil {
		other.Send(jamgroups.Friends, friendRemoved, content.Message{"+0x78": jamcodec.ID16(sess.Account().ID)})
		other.UpdateFriendGame(sess.Account())
	}
	sess.Logf("[friends] Removed %s", friend.Name)
}

func isFriend(s *lobby.Server, me, other *accounts.Account) bool {
	friends, err := s.Social.FriendsOf(me)
	if err != nil {
		return false
	}
	for _, f := range friends {
		if f == other {
			return true
		}
	}
	return false
}

// setStatusHandler is the status dropdown: remember it and send the presence and the party state again.
func setStatusHandler(sess *lobby.Session, value jamcodec.Message) {
	status := 1
	if _, present := value["+0x78"]; present {
		status = int(jamcodec.UintAt(value, "+0x78"))
	}
	name, known := content.StatusNames[status]
	if !known {
		sess.Logf("[friends] Unknown status %d", status)
		return
	}
	s := sess.Server
	account := sess.Account()
	s.Social.SetStatus(account, status)
	sess.Send(jamgroups.Friends, presence, content.Message{"+0x78": s.Social.OwnPresence(account)})
	told := s.NotifyFriends(account)
	// The party panel tiles, the player's own card among them, read the status only when a party state arrives, so
	// the card kept its old colour until the menu was rebuilt.
	s.NotifyParty(s.Social.PartyOf(account))
	sess.Logf("[friends] Status -> %s (presence to the client and %d online friend(s))", name, told)
}

// befriend shows two new friends each other, the other one only when online: the list entry, the presence and the
// cards. The presence goes after the entry: the client drops a presence record of anyone not on its list.
func befriend(sess *lobby.Session, other *accounts.Account) {
	s := sess.Server
	for _, pair := range [][2]*accounts.Account{{sess.Account(), other}, {other, sess.Account()}} {
		me, friend := pair[0], pair[1]
		recipient := sess
		if me != sess.Account() {
			recipient = s.SessionOf(me.ID)
		}
		if recipient == nil {
			continue
		}
		cards, err := s.Social.FriendCards(me)
		if err != nil {
			sess.Warnf("[!] Friend cards failed: %v", err)
			continue
		}
		recipient.Send(jamgroups.Friends, friendAdded, content.Message{"+0x78": services.FriendEntry(friend)})
		recipient.Send(jamgroups.Friends, presence, content.Message{"+0x78": s.Social.Presence(friend)})
		recipient.Send(jamgroups.Lobby, lobby.FriendCards, content.Message{"+0x78": cards})
		recipient.UpdateFriendGame(friend)
	}
}
