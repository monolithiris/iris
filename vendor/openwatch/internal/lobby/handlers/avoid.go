// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"errors"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
)

// Avoid as Teammate (accounts.AddAvoid; the matchmaker keeps the players apart). The player menu of a player sends 22208,
// and 22209 when the entry is checked; the client checks it for the players of the avoid list (content.Avoided, 20821),
// and lists them in the Social panel's "Avoided Teammates" (07C/82E4). The list goes at the login, after each change
// and when an avoid ends (sendAvoids).

const (
	// avoidPlayer and unavoidPlayer are {+0x78 content.AvoidEntry of the player the menu is for}, copied from that
	// player's record (seen in game 2026-11-26).
	avoidPlayer   = 22208
	unavoidPlayer = 22209
	avoidedList   = 20821
	// playerRecord is 20816 {+0x78 record}. It fills the player cache and adds a Nearby Players entry.
	playerRecord = lobby.PlayerCard
	// avoidDone is 20822 {+0x78 id}: "[name] will no longer be matched onto your team for 7 days." (07C/8184; the 7 is the
	// client's own).
	avoidDone = 20822
	// The 20803 codes (partyError) of a refused avoid.
	avoidFriend = 113 // "You are unable to avoid players on your friends list."
	avoidFull   = 114 // "You may not add more than 3 players to the Avoid As Teammate list. ..."
	avoidCannot = 115 // "This recent player cannot be avoided at this time, ..."
)

func registerAvoids(s *lobby.Server) {
	s.Router.Add(jamgroups.SocialOut, avoidPlayer, avoidHandler)
	s.Router.Add(jamgroups.SocialOut, unavoidPlayer, unavoidHandler)
}

// avoidTarget is the account of the player a 22208 or 22209 names: its BNetAccountID, else its PlayerID.
func avoidTarget(s *lobby.Server, value jamcodec.Message) *accounts.Account {
	entry := jamcodec.MessageAt(value, "+0x78")
	lo := jamcodec.UintAt(jamcodec.MessageAt(entry, "+0x10"), "+0x0")
	if lo == 0 {
		lo = jamcodec.UintAt(jamcodec.MessageAt(entry, "+0x0"), "+0x0")
	}
	account, _ := s.Accounts.ByID(lo)
	return account
}

func avoidHandler(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	me, target := sess.Account(), avoidTarget(s, value)
	refuse := func(code int, why string) {
		sess.Send(jamgroups.Lobby, partyError, content.Message{"+0x78": code})
		sess.Logf("[avoid] Refused (%d): %s", code, why)
	}
	switch {
	case target == nil || target.Virtual || target.ID == me.ID:
		refuse(avoidCannot, "not a player who can be avoided")
		return
	case !sess.Profile().HasMet(target.Name, time.Now()):
		refuse(avoidCannot, "not met in a match within 7 days")
		return
	case isFriend(s, me, target):
		refuse(avoidFriend, target.Name+" is a friend")
		return
	}
	now := time.Now()
	added, err := sess.Profile().AddAvoid(target.Name, now)
	if errors.Is(err, accounts.ErrAvoidsFull) {
		refuse(avoidFull, "the list is full")
		return
	}
	if added {
		sess.Save()
		avoidedBy(sess, target, now)
		sess.Send(jamgroups.Lobby, avoidDone, content.Message{"+0x78": jamcodec.ID16(target.ID)})
		sess.Logf("[avoid] Avoids %s", target.Name)
	}
	sendAvoids(sess)
}

// restoreAvoids fills the player cache before the sign-in avoid list. The caller holds the state lock.
func restoreAvoids(sess *lobby.Session) {
	s := sess.Server
	for _, a := range sess.Profile().ActiveAvoids(time.Now()) {
		if account, _ := s.Accounts.ByID(accounts.ID(a.Name)); account != nil {
			sess.Send(jamgroups.Lobby, playerRecord, content.Message{"+0x78": s.Social.PlayerRecord(account)})
			sess.Send(jamgroups.Lobby, removeNearbyPlayer, content.Message{"+0x78": jamcodec.ID16(account.ID)})
		}
	}
	sendAvoids(sess)
}

// The player menu offers Avoid only for a cached player.
func sendAvoids(sess *lobby.Session) {
	sess.Send(jamgroups.Lobby, avoidedList, sess.Server.Content.Avoided(sess.Profile()))
}

// endAvoids sends the avoid list again when an avoid of the player ended. The caller holds the state lock.
func endAvoids(sess *lobby.Session) {
	if sess.Profile().DropEndedAvoids(time.Now()) {
		sess.Save()
		sendAvoids(sess)
		retryQueues(sess.Server)
		sess.Logf("[avoid] An avoid ended")
	}
}

// retryQueues places the waiting parties again: an avoid that ended may let a match start. The caller holds the state lock.
func retryQueues(s *lobby.Server) {
	if s.Matchmaker != nil {
		s.Matchmaker.Retry(0)
	}
}

// avoidedBy keeps the avoid in the avoided player's profile, and gives that player the client's avoid letter (letter 6,
// shown at its next login) when accounts.NoteAvoidedBy says so.
func avoidedBy(sess *lobby.Session, target *accounts.Account, now time.Time) {
	if target.Profile.NoteAvoidedBy(sess.Account().Name, now) {
		letter, _ := content.LetterTypeNamed("avoid")
		if _, err := target.Profile.AddLetter(letter.Index, now); err != nil {
			sess.Logf("[avoid] No letter for %s: %v", target.Name, err)
		} else {
			sess.Logf("[avoid] %s is avoided by %d players: the avoid letter is given", target.Name, len(target.Profile.AvoidedBy))
		}
	}
	if err := target.Save(); err != nil {
		sess.Warnf("[!] Could not save %s's avoiders: %v", target.Name, err)
	}
}

func unavoidHandler(sess *lobby.Session, value jamcodec.Message) {
	if target := avoidTarget(sess.Server, value); target != nil && sess.Profile().RemoveAvoid(target.Name) {
		sess.Save()
		retryQueues(sess.Server)
		sess.Logf("[avoid] No longer avoids %s", target.Name)
	}
	sendAvoids(sess)
}

// AvoidsChanged sends a logged-in player its avoid list again after an admin changed it. The caller holds the state lock.
func AvoidsChanged(s *lobby.Server, accountLo uint64) {
	if sess := s.SessionOf(accountLo); sess != nil && sess.LoggedIn() {
		sendAvoids(sess)
	}
}

// noteMet keeps in the profiles of the account and of each other player on a team of the match that they met, which lets
// either avoid the other (accounts.HasMet). A spectator meets no one. Only a profile that changed is written. The caller
// holds the state lock.
func noteMet(s *lobby.Server, accountLo uint64, match [2]uint64, team int) {
	me, _ := s.Accounts.ByID(accountLo)
	if me == nil || me.Virtual || team < 0 {
		return
	}
	now := time.Now()
	changed := false
	for _, id := range s.Social.MatchPlayers(match, nil) {
		other, _ := s.Accounts.ByID(id)
		if other == nil || other.Virtual || other.ID == me.ID {
			continue
		}
		changed = me.Profile.NoteMet(other.Name, now) || changed
		if other.Profile.NoteMet(me.Name, now) {
			if err := other.Save(); err != nil {
				s.Log.Warnf("[!] Could not save %s's players met: %v", other.Name, err)
			}
		}
	}
	if changed {
		if err := me.Save(); err != nil {
			s.Log.Warnf("[!] Could not save %s's players met: %v", me.Name, err)
		}
	}
}
