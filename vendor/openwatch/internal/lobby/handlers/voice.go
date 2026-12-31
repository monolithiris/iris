// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
	"openwatch/internal/voice"
)

// Voice chat: the client asks for Vivox credentials with a request number and drops an answer of a number it did not
// ask with (internal/voice). With no voice settings the requests are logged and left unanswered, as before.
//
// A player's voice channels are its own, chosen from the lobby's state (voiceChats): the one its client names after its
// party's chat channel and, while it plays in a match, the ones named after its team's chat channel {match, 5, team} and
// the match's {match, 6, 0} (voice.ChatChannelName). A join (51401) is signed only for one of them: a party's id reaches anyone who browses the
// group finder, and the token is the only gate on the voice server, so a channel name the client makes up is logged and
// left unanswered.

const (
	voiceLoginRequest   = 51400
	voiceChannelRequest = 51401
	voiceLoginAnswer    = 51500
	voiceChannelAnswer  = 51501
)

func registerVoice(s *lobby.Server) {
	s.Router.Add(jamgroups.VoiceOut, voiceLoginRequest, voiceLogin)
	s.Router.Add(jamgroups.VoiceOut, voiceChannelRequest, voiceChannel)
	// 51402 comes every few seconds and tells the channel's members (activeVoice): it keeps the stricter bound of the
	// handlers that reach other players.
	s.Router.AddFanOut(jamgroups.VoiceOut, voiceActiveChannel, voiceActive)
}

const (
	voiceActiveChannel = 51402
	voiceMember        = 51502
)

// voiceActive is 51402: the client talks in the channel of that number and asks who the member +0x78 names is (by its
// voice user name, which the client has from the member's entry in the channel). It is answered 51502 for that member
// only, and only when the member is one of the channel's: retail answers with one member record right after each member
// joins the channel, and a record sent before the client has the member is logged by it as one of an unknown member
// (an unasked record arrived 80 to 120 ms before the member, measured on the 1.74 client 2026-11-13). The client sends
// 51402 again every few seconds. The channel is its team's when the number is that one's, else its party's
// (activeVoice).
func voiceActive(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	voice := s.Voice
	me := sess.Account()
	channel := uint32(jamcodec.UintAt(value, "+0xA0"))
	if voice == nil {
		return
	}
	c, ok := activeVoice(sess, channel)
	if !ok || c.kind != "party" && silenced(sess) {
		return
	}
	first := s.VoiceChannels[me.ID] != channel
	s.VoiceChannels[me.ID] = channel
	if first {
		sess.Logf("[voice] %s talks in channel %d (kind %d) of its %s", me.Name, channel, jamcodec.UintAt(value, "+0xA4"), c.kind)
	}
	asked := jamcodec.StringAt(value, "+0x78")
	for _, account := range c.members {
		if voice.MemberName(account) == asked {
			sess.Send(jamgroups.Voice, voiceMember, jamcodec.Message{
				"+0x78": jamcodec.ID16(account), "+0x88": 0, "+0x90": asked, "+0xB8": channel, "+0xC0": c.chat, "+0xD8": 0,
			})
			return
		}
	}
}

func voiceLogin(sess *lobby.Session, value jamcodec.Message) {
	request := uint32(jamcodec.UintAt(value, "+0x7C"))
	voice := sess.Server.Voice
	if voice == nil {
		sess.Logf("[voice] %s asked for its login (request %d); the server has no voice settings", sess.Account().Name, request)
		return
	}
	if !voiceAsk(sess, 0, "logins") {
		return
	}
	sess.Send(jamgroups.Voice, voiceLoginAnswer, voice.LoginCredentials(sess.Account().ID, request, sess.ReachHost()))
	sess.Logf("[voice] %s: login credentials (request %d)", sess.Account().Name, request)
}

func voiceChannel(sess *lobby.Session, value jamcodec.Message) {
	request := uint32(jamcodec.UintAt(value, "+0x78"))
	name := jamcodec.StringAt(value, "+0x88")
	voice := sess.Server.Voice
	if voice == nil {
		sess.Logf("[voice] %s asked to join a channel (request %d); the server has no voice settings", sess.Account().Name, request)
		return
	}
	if !voiceAsk(sess, 1, "channels") {
		return
	}
	c, ok := ownVoice(sess, name)
	if !ok {
		sess.Logf("[voice] %s asked to join a channel that is not its own (request %d, kind %d, %d characters); not answered",
			sess.Account().Name, request, jamcodec.UintAt(value, "+0xB0"), len(name))
		return
	}
	if c.kind != "party" && silenced(sess) {
		sess.Logf("[voice] %s is silenced: its %s channel is not signed (request %d)", sess.Account().Name, c.kind, request)
		return
	}
	answer := voice.ChannelCredentials(sess.Account().ID, request, name, sess.ReachHost())
	sess.Send(jamgroups.Voice, voiceChannelAnswer, answer)
	sess.Logf("[voice] %s: channel credentials of its %s channel (request %d, kind %d, %d characters)", sess.Account().Name,
		c.kind, request, jamcodec.UintAt(value, "+0xB0"), len(name))
}

// voiceAsk reports whether the session's voice credentials request of kind may be answered (Session.TakeVoiceAsk): a
// token is signed for each, so a client cannot have the lobby sign without end. Past the bound the request is not
// answered, and logged once a minute.
func voiceAsk(sess *lobby.Session, kind int, what string) bool {
	ok, log := sess.TakeVoiceAsk(kind, sess.Server.Now())
	if log {
		sess.Logf("[voice] %s asked for more than %d voice %s in a minute; those past it are not answered", sess.Account().Name,
			lobby.VoiceAskBurst, what)
	}
	return ok
}

// teamChatType is the type (+0x10) of a team's chat channel of a match, as the client numbers it.
const teamChatType = 5

// voiceChat is one of a player's own voice channels: whose it is ("party", "team" or "match"), the chat channel the client names
// it after, its name and the accounts in it.
type voiceChat struct {
	kind    string
	chat    jamcodec.Message
	name    string
	members []uint64
}

// ownVoice is the player's own voice channel of that name; false for any other name.
func ownVoice(sess *lobby.Session, name string) (voiceChat, bool) {
	if c, ok := partyVoice(sess); ok && c.name == name {
		return c, true
	}
	if c, ok := teamVoice(sess); ok && c.name == name {
		return c, true
	}
	if c, ok := matchVoice(sess); ok && c.name == name {
		return c, true
	}
	return voiceChat{}, false
}

// activeVoice is the channel a 51402 of that number reports: the team's or the match's when the number is its channel's,
// else the party's while the player is in a group, whatever the number, as before; false when it is neither.
func activeVoice(sess *lobby.Session, number uint32) (voiceChat, bool) {
	party, ok := partyVoice(sess)
	group := ok && len(party.members) > 1
	if group && voice.ChannelNumber(party.name) == number {
		return party, true
	}
	if team, ok := teamVoice(sess); ok && voice.ChannelNumber(team.name) == number {
		return team, true
	}
	if match, ok := matchVoice(sess); ok && voice.ChannelNumber(match.name) == number {
		return match, true
	}
	return party, group
}

// partyVoice is the voice channel of the player's party, named after the party's chat channel; false with no party.
func partyVoice(sess *lobby.Session) (voiceChat, bool) {
	party := sess.Server.Social.PartyIfAny(sess.Account())
	if party == nil {
		return voiceChat{}, false
	}
	members := make([]uint64, len(party.Members))
	for i, account := range party.Members {
		members[i] = account.ID
	}
	chat := party.ChatChannel()
	return voiceChat{"party", chat, voice.ChatChannelName(chat), members}, true
}

// teamVoice is the voice channel of the player's team while it plays in a match: the match whose chat the lobby put it
// in, the team the game server has it on there (gameTeam, as the game server pushed it), named after that team's chat
// channel {match, 5, team}, with the accounts the game server has on that team. False when it plays in no match, watches
// one, or no team was told. A lookup: no call to the game server.
func teamVoice(sess *lobby.Session) (voiceChat, bool) {
	match, team, ok := gameTeam(sess)
	if !ok {
		return voiceChat{}, false
	}
	chat := content.Message{"+0x0": jamcodec.ID16Hi(match[0], match[1]), "+0x10": teamChatType, "+0x14": team}
	members := sess.Server.Social.TeamMembers(match, team, nil)
	return voiceChat{"team", chat, voice.ChatChannelName(chat), members}, true
}

// roomMatchVoiceOff takes everyone in the match's chat out of the match's voice room when the room's Match Voice Chat
// went off (was: the settings before) while the room plays a match: the voice server refuses the join tokens signed
// while it was on. The caller holds the state lock.
func roomMatchVoiceOff(s *lobby.Server, room *services.CustomRoom, was jamcodec.Message) {
	if s.VoiceRooms == nil || room.Match == [2]int64{} || !jamcodec.BoolAt(was, "+0x1EC") || jamcodec.BoolAt(room.Settings, "+0x1EC") {
		return
	}
	chat := content.Message{"+0x0": jamcodec.ID16Hi(uint64(room.Match[0]), uint64(room.Match[1])), "+0x10": services.ChannelMatch, "+0x14": 0}
	for _, a := range s.Social.ChannelMembers(chat) {
		s.VoiceRooms.Leave(a.ID, chat)
	}
}

// matchVoice is the voice channel of the match whose chat the lobby put the player in, named after that chat channel
// {match, 6, 0}, with the accounts in that chat: only a custom game room's match with the room's Match Voice Chat on
// (+0x1EC, Settings > Lobby, off by default), the one place the client offers it; false otherwise, so a matchmade match
// or a room with it off has no voice room of both teams. The client asks for it when the player picks the match
// channel, and waited 10 s for an answer that never came before it was signed.
func matchVoice(sess *lobby.Session) (voiceChat, bool) {
	social := sess.Server.Social
	chat := social.MatchChatOf(sess.Account())
	if chat == nil {
		return voiceChat{}, false
	}
	party := roomParty(sess.Server, sess.Account())
	if party == nil || party.Custom == nil || !jamcodec.BoolAt(party.Custom.Settings, "+0x1EC") {
		return voiceChat{}, false
	}
	if match := chatMatch(chat); party.Custom.Match != [2]int64{int64(match[0]), int64(match[1])} {
		return voiceChat{}, false
	}
	in := social.ChannelMembers(chat)
	members := make([]uint64, len(in))
	for i, account := range in {
		members[i] = account.ID
	}
	return voiceChat{"match", chat, voice.ChatChannelName(chat), members}, true
}
