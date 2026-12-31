// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/lobby"
	"openwatch/internal/progression"
)

// The match reports' one step (progression.Apply): a result (GameResult), the criteria met during a match (GameProgress),
// the leave of a match before its result (leftEarly) and a change to the profile outside a match (ProfileChanged: its level
// or unlocks) all go through takeReport, which applies the report to the player's profile, saves it once and sends the
// client only what the outcome lists, in its order.
//
// A player whose lobby link is gone keeps the report: its account is read from the registry (the open account, else its
// saved file), the report applied and saved, and nothing is sent; the client reads the profile at its next login.

// taken is a report taken into an account's profile: the session it was sent to (nil: the player is offline) and what it
// changed.
type taken struct {
	s       *lobby.Server
	sess    *lobby.Session
	account *accounts.Account
	out     progression.Outcome
}

// takeReport applies a match report to the account's profile, saves the profile once when it changed and sends the
// client what the outcome lists. ok is false when the account has no profile to take it (unknown, or the bot). The caller
// holds the state lock.
func takeReport(s *lobby.Server, id uint64, rep progression.Report, now time.Time) (t taken, ok bool) {
	t.s, t.sess = s, s.SessionOf(id)
	if t.sess != nil {
		t.account = t.sess.Account()
	} else if s.Accounts != nil {
		account, err := s.Accounts.ByID(id)
		if err != nil {
			t.warnf("[!] The report of %s for account %X is lost: its profile could not be read: %v", rep.Match.Label(), id, err)
			return t, false
		}
		t.account = account
	}
	if t.account == nil || t.account.Virtual {
		return t, false
	}
	ctx := progression.Context{Now: now, Custom: roomParty(s, t.account) != nil, Friend: withAFriend(s, t.account)}
	if r := rep.Result; r != nil && !r.Left && !r.Tutorial {
		ctx.PassPool, ctx.Passes = passesEarned(s, *r)
		ctx.Rated = ratedSeat(s, *r)
	}
	if party := s.Social.PartyIfAny(t.account); party != nil {
		ctx.Grouped = len(party.Members) > 1
	}
	level := t.account.Profile.Level
	t.out = progression.New(s.Content).Apply(t.account.Profile, rep, ctx)
	if t.out.Changed {
		if err := t.account.Save(); err != nil {
			t.warnf("[!] Could not save the profile: %v", err)
		}
	}
	if t.sess != nil {
		// the end screen reads the rating beside the progression rows (24304)
		t.sess.SendAll(s.Content.RatingMessages(t.account.Profile, t.out.Rating, t.sess.Ident().Patched))
		t.sess.SendAll(t.out.Messages(s.Content, t.account.Profile))
	}
	if t.account.Profile.Level != level {
		CardChanged(s, t.account) // 24304 has the new level, not its border
	}
	return t, true
}

// ProfileChanged judges the achievements an account's profile meets after a change outside a match's result: its level and
// unlocks as an operator's account.balance or account.give, a box opened or a purchase left them (a custom game's level is
// judged with its result). A player online gets 28002 and the reward's unlock at once; an offline one earns them in its saved
// profile, which its next login lists. The caller holds the state lock and has saved the change.
func ProfileChanged(s *lobby.Server, id uint64) {
	t, ok := takeReport(s, id, progression.OfProfile(), s.Now())
	if ok {
		logEarned(t, t.out.Earned, "28002")
	}
}

// logf logs a line for the report's player: with its session's prefix, else with its account named as offline.
func (t taken) logf(format string, args ...any) {
	switch {
	case t.sess != nil:
		t.sess.Logf(format, args...)
	case t.s.Log != nil:
		t.s.Log.Infof(t.offline()+format, args...)
	}
}

// warnf is logf for a warning.
func (t taken) warnf(format string, args ...any) {
	switch {
	case t.sess != nil:
		t.sess.Warnf(format, args...)
	case t.s.Log != nil:
		t.s.Log.Warnf(t.offline()+format, args...)
	}
}

// offline is the prefix of a line about a player with no session.
func (t taken) offline() string {
	if t.account == nil {
		return "[offline] "
	}
	return "[" + t.account.Name + ", offline] "
}

// sent says how the client got what a report changed: the message, or nothing while the player is offline.
func (t taken) sent(message string) string {
	if t.sess == nil {
		return "saved, offline"
	}
	return message
}
