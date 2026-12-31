// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
)

// Client notes: fire-and-forget client notifications that require no reply.
const (
	// clientLocale is 21809 {+0x78 locale string}, sent alongside login (21800).
	clientLocale = 21809
	// clientExit is 21802 {+0x78 bool}: true when quitting the game, false when returning to login.
	clientExit = 21802
	// clientActive is 21814 {}: periodic menu activity heartbeat (not logged).
	clientActive = 21814
	// voiceTalking is 21707 {+0x78 u8}: active voice channel index (team, match, or group).
	voiceTalking = 21707
	// playerSquelched is 21704 {+0x78 player id, +0x88 bool}: true when Squelch Chat is enabled for that player.
	playerSquelched = 21704
	// whisperShown is 27005 {+0x78 sender id}: sent when an incoming whisper (27117) is displayed (not logged).
	whisperShown = 27005
)

func registerClientNotes(s *lobby.Server) {
	s.Router.Add(jamgroups.OutConnect, clientLocale, func(sess *lobby.Session, value jamcodec.Message) {
		sess.Logf("[<<<] Client locale %q", jamcodec.StringAt(value, "+0x78"))
	})
	s.Router.Add(jamgroups.OutConnect, clientExit, func(sess *lobby.Session, value jamcodec.Message) {
		if jamcodec.BoolAt(value, "+0x78") {
			sess.Logf("[<<<] The player quits the game")
		} else {
			sess.Logf("[<<<] The player logs out (back to the login screen)")
		}
	})
	s.Router.Add(jamgroups.OutConnect, clientActive, func(*lobby.Session, jamcodec.Message) {})
	s.Router.Add(jamgroups.ChatOut, voiceTalking, func(sess *lobby.Session, value jamcodec.Message) {
		sess.Logf("[voice] Active channel %d (the client's own note)", jamcodec.UintAt(value, "+0x78"))
	})
	s.Router.Add(jamgroups.ChatOut, playerSquelched, func(sess *lobby.Session, value jamcodec.Message) {
		who := "an unknown player"
		if a, err := s.Accounts.ByID(jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0")); err == nil && a != nil {
			who = a.Name
		}
		if jamcodec.BoolAt(value, "+0x88") {
			sess.Logf("[chat] Squelched %s", who)
		} else {
			sess.Logf("[chat] Unsquelched %s", who)
		}
	})
	s.Router.Add(jamgroups.FriendsOut, whisperShown, func(*lobby.Session, jamcodec.Message) {})
}
