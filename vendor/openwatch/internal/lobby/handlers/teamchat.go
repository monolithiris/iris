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

// Team chat (services.TeamChannel): the matchmaker seats a match's players in their teams' chats at its start, from the
// roster. The game server is the authority on teams and pushes every team it sets (gamehost.Joined and TeamChanged: a
// side the mode applies, a mode that sorts its players at their spawn, the lobby's own commands, a custom game room's
// move); the lobby records it (services.Social.SetMatchTeam) and puts the player in that team's chat (noteTeam). So a
// line in a team's chat reaches only the players the game server has on that team of that match, whichever team's chat the line was written in (teamChatNow), and team
// voice goes by the same record (teamVoice): a lookup, never a call to the game server.

// matchKey is a match's id as the chat channels carry it.
func matchKey(id gamehost.MatchID) [2]uint64 { return [2]uint64{uint64(id[0]), uint64(id[1])} }

// chatMatch is the match id of a match's or team's chat channel.
func chatMatch(chat content.Message) [2]uint64 {
	id := jamcodec.MessageAt(chat, "+0x0")
	return [2]uint64{jamcodec.UintAt(id, "+0x0"), jamcodec.UintAt(id, "+0x8")}
}

// gameTeam is the match and team the game server has the player on: the match whose chat the lobby put it in, the team
// the game server last told for it there; false when it plays in no match, watches, or no team was told.
func gameTeam(sess *lobby.Session) (match [2]uint64, team int, ok bool) {
	chat := sess.Server.Social.MatchChatOf(sess.Account())
	if chat == nil {
		return match, 0, false
	}
	match = chatMatch(chat)
	team, ok = sess.Server.Social.MatchTeam(match, sess.Account().ID)
	return match, team, ok && team >= 0
}

// GameTeamChanged is gamehost.TeamChanged: the match set the player's team (at its seat or a change after). The lobby
// records it and moves the player's team chat, and with it its team voice room. The caller holds the state lock.
func GameTeamChanged(s *lobby.Server, ev gamehost.TeamChanged) {
	noteTeam(s, ev.Account, matchKey(ev.Match), ev.Team)
	seatMatchTeam(s, ev)
	if sess := s.SessionOf(ev.Account); sess != nil {
		sess.SetFriendMatchTeam(ev)
	}
}

// seatMatchTeam moves the seat of a player of a custom game room's match to the team the match put it on (a mode's side,
// a mode that sorts its players), when that team has a free seat in the room: the room's next sync (syncRoomMatch) would
// move the player back otherwise. A player on no team, or seated as unassigned or a spectator, keeps its seat.
func seatMatchTeam(s *lobby.Server, ev gamehost.TeamChanged) {
	if ev.Team != 0 && ev.Team != 1 {
		return
	}
	for _, party := range s.Social.CustomRooms() {
		room := party.Custom
		if room.Match != [2]int64(ev.Match) {
			continue
		}
		if seat, ok := room.Slots[ev.Account]; ok && seat.Section == services.SectionTeams && seat.Team != ev.Team {
			if place, free := teamSeat(room, ev.Account, ev.Team); free {
				room.Slots[ev.Account] = place
				publishRoster(s, party)
			}
		}
		return
	}
}

// noteTeam records the team the game server has the account on in the match and puts its player, when online and in
// that match's chat, in that team's chat (none for a spectator): its client leaves the chat it held (20404), which takes
// it out of that team's voice room, and joins the new one (20402), whose voice channel is then its own.
func noteTeam(s *lobby.Server, account uint64, match [2]uint64, team int) {
	s.Social.SetMatchTeam(match, account, team)
	sess := s.SessionOf(account)
	if sess == nil {
		return
	}
	if chat := s.Social.MatchChatOf(sess.Account()); chat == nil || chatMatch(chat) != match {
		return
	}
	seatTeamChat(sess, match, team, team >= 0)
}

// movedTo is noteTeam for a move the lobby made itself (.team1, a side's choice, a room's move) once the game server
// took it: the player's match is the one whose chat it is in. The TeamChanged the match sends for it then changes nothing.
func movedTo(sess *lobby.Session, team int) {
	chat := sess.Server.Social.MatchChatOf(sess.Account())
	if chat == nil {
		return
	}
	noteTeam(sess.Server, sess.Account().ID, chatMatch(chat), team)
}

// syncTeamChat puts the player in the chat of the team the game server has it on (gameTeam): a seat that is not that
// one is left; nothing for a player whose seat is right already.
func syncTeamChat(sess *lobby.Session) {
	match, team, ok := gameTeam(sess)
	seatTeamChat(sess, match, team, ok)
}

// seatTeamChat puts the player in the chat of the team of the match it plays on (ok), or out of its team chat (!ok): its
// client leaves the chat it held (20404) and joins the new one (20402).
func seatTeamChat(sess *lobby.Session, match [2]uint64, team int, ok bool) {
	s := sess.Server
	me := sess.Account()
	var left, joined content.Message
	if ok {
		left, joined = s.Social.SetTeamChat(me, match, team)
	} else {
		left = s.Social.LeaveTeamChat(me.ID, nil)
	}
	if left != nil {
		sess.Send(jamgroups.ChatIn, 20404, content.Message{"+0x78": left})
	}
	if joined != nil {
		sess.Send(jamgroups.ChatIn, 20402, content.Message{"+0x78": joined})
	}
	if left != nil || joined != nil {
		sess.Logf("[chat] %s's team chat follows its team in the match", me.Name)
	}
}

// teamChatNow is where a line the player wrote in a team chat goes: the chat of the team the game server has it on now, in
// the match it plays (gameTeam), whatever team the channel it wrote in names. Its client can still hold the chat of a team
// it left (both teams' chats carry the match's id), and a line names no team by choice: team chat is the writer's own
// team's, so the game server's record decides, never the channel. The player is first put in that chat when it is not
// (syncTeamChat), and the members are those of the chat the game server has on that team. False for a player in no team
// of the channel's match (a spectator, or a channel of another match): its line is refused.
func teamChatNow(sess *lobby.Session, written content.Message) (content.Message, []*accounts.Account, bool) {
	match, team, ok := gameTeam(sess)
	if !ok || chatMatch(written) != match {
		return nil, nil, false
	}
	syncTeamChat(sess)
	social := sess.Server.Social
	channel := services.TeamChannel(match, team)
	members := slices.DeleteFunc(social.ChannelMembers(channel), func(a *accounts.Account) bool {
		t, ok := social.MatchTeam(match, a.ID)
		return !ok || t != team
	})
	return channel, members, true
}
