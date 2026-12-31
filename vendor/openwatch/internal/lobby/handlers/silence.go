// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"fmt"
	"slices"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/services"
	"openwatch/internal/tasks"
)

// Silence (a chat ban, accounts.Profile.Silenced): the lobby refuses a silenced player's lines in every chat channel
// but its group's (General, the match's, the team's), and its whispers but those to its friends, and signs no join of
// its team's voice channel nor answers its talk there; its group's voice stays. It is never kicked. The client shows
// its own silence popup at the login (content.SilenceFlag) and its silence box in place of its chat input
// (content.Restrictions, SlotSilence), which the login and each push of the profile send. Each refused line is answered
// with a line of the server's own in the client's own wording (tellSilence), and the admin's reason, when there is one,
// is told at each login and when the silence is set (tellSilenceReason).

// The client's own silence texts, 07C/6C67 and 6C68.
const (
	silencedFor     = "You have been silenced for %s due to multiple reports of abusive chat from other players."
	silencedForever = "You have been silenced permanently due to repeated abusive chat or spam violations."
	silenceReason   = "Reason for your silence: %s"
)

func silenced(sess *lobby.Session) bool { return sess.Profile().Silenced(sess.Server.Now()) }

// tellSilence tells a silenced player whose line was refused that it is silenced, and for how long (SilenceText), in a
// line of the server's own.
func tellSilence(sess *lobby.Session) {
	s := sess.Server
	text := lobby.CutText(SilenceText(sess.Profile(), s.Now()), s.Settings.ChatMaxRunes)
	sess.Send(jamgroups.ChatIn, 20400, services.SystemLine(text))
}

// tellSilenceReason tells a silenced player the admin's reason in a line of the server's own, as the client's silence box
// has no place for it. A silence with no reason tells nothing.
func tellSilenceReason(sess *lobby.Session) {
	s := sess.Server
	if reason := sess.Profile().SilenceReason; reason != "" {
		text := lobby.CutText(fmt.Sprintf(silenceReason, reason), s.Settings.ChatMaxRunes)
		sess.Send(jamgroups.ChatIn, 20400, services.SystemLine(text))
	}
}

// SilenceText is the line a silenced player is shown at now: the client's own sentence with the time left, or the one of a
// silence for ever, and the admin's reason after it.
func SilenceText(p *accounts.Profile, now time.Time) string {
	text := silencedForever
	if p.SilencedUntil != accounts.Forever {
		text = fmt.Sprintf(silencedFor, timeLeft(time.Unix(p.SilencedUntil, 0).Sub(now)))
	}
	if p.SilenceReason != "" {
		text += " Reason: " + p.SilenceReason
	}
	return text
}

// timeLeft is a time as the client's silence box counts it: in days from one day, else in hours from one hour, else in
// minutes, rounded down and at least 1 ("1 day" for a silence of 2 days just set, shown in the 1.74 client 2026-11-20).
func timeLeft(d time.Duration) string {
	unit, name := time.Minute, "minute"
	switch {
	case d >= 24*time.Hour:
		unit, name = 24*time.Hour, "day"
	case d >= time.Hour:
		unit, name = time.Hour, "hour"
	}
	n := int64(max(1, d/unit))
	if n != 1 {
		name += "s"
	}
	return fmt.Sprintf("%d %s", n, name)
}

// silencedLine refuses a silenced player's line in any channel but its group's, and tells the player why. It reports
// whether it refused the line.
func silencedLine(sess *lobby.Session, channel jamcodec.Message) bool {
	kind, _ := jamcodec.Uint(channel["+0x10"])
	if kind == services.ChannelGroup || !silenced(sess) {
		return false
	}
	tellSilence(sess)
	sess.Logf("[chat #%v] %s is silenced, not delivered", kind, sess.Account().Name)
	return true
}

// silencedWhisper refuses a silenced player's whisper to anyone but a friend, and tells the player why. It reports whether
// it refused the whisper.
func silencedWhisper(sess *lobby.Session, target *accounts.Account) bool {
	if target.Virtual || !silenced(sess) || slices.Contains(sess.Profile().Friends, target.Name) {
		return false
	}
	tellSilence(sess)
	sess.Logf("[whisper] %s is silenced, not delivered", sess.Account().Name)
	return true
}

// silenceAtLogin tells a player silenced at its login the reason of its silence, once its menu is up. A panic in it is
// logged and ends only it.
func silenceAtLogin(ctx context.Context, sess *lobby.Session) {
	s := sess.Server
	tasks.Contain(sess, "the silence reason", func() {
		s.LockState()
		defer s.UnlockState()
		if ctx.Err() == nil && silenced(sess) {
			tellSilenceReason(sess)
		}
	})
}

// endSilence takes a silence that ran out off the player's profile and pushes it, as lifting one does: the client keeps its
// silence box and refuses its General lines until it is told. The caller holds the state lock.
func endSilence(sess *lobby.Session) {
	p := sess.Profile()
	if p.SilencedUntil == 0 || silenced(sess) {
		return
	}
	p.SilencedUntil, p.SilenceReason = 0, ""
	sess.Save()
	sess.PushState(nil)
	sess.Logf("[chat] the silence of %s is over", sess.Account().Name)
}

// untilRefresh is the wait to the player's next refresh: offlineRefresh, or less when its silence ends before.
func untilRefresh(sess *lobby.Session) time.Duration {
	s := sess.Server
	s.LockState()
	defer s.UnlockState()
	until := sess.Profile().SilencedUntil
	if until == accounts.Forever || !silenced(sess) {
		return offlineRefresh
	}
	return min(offlineRefresh, time.Unix(until, 0).Sub(s.Now()))
}

// Silenced is what a silence set from outside a handler (the admin surface's account.silence) does to a connected
// player, after the push of its profile showed it the silence box: it is told the reason, and taken out of its team's
// and its match's voice rooms on the built-in voice server, which also refuses the join tokens of those rooms it was
// given before (voiceserver.Server.Leave). The caller holds the state lock.
func Silenced(s *lobby.Server, account *accounts.Account) {
	sess := s.SessionOf(account.ID)
	if sess == nil || !sess.LoggedIn() || !silenced(sess) {
		return
	}
	tellSilenceReason(sess)
	if s.VoiceRooms == nil {
		return
	}
	if c, ok := teamVoice(sess); ok {
		s.VoiceRooms.Leave(account.ID, c.chat)
	}
	if chat := s.Social.MatchChatOf(account); chat != nil { // whatever the room's Match Voice Chat says now: a token
		s.VoiceRooms.Leave(account.ID, chat) // signed while it was on is refused all the same
	}
}
