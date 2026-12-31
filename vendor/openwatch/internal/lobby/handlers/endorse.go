// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
)

// 52100 +0xA0 carries the match ID from 51800 +0x78 +0x0. The client counts the gift after 52000.
const endorseID = 52100
const minEndorsementPlayedMS = accounts.EndorseMinPlayed * 1000

// The categories from 054/0x168 use m_teamAvailability 2 (all) or 0 (teammates).
var endorsementNeedsTeammate = map[uint64]bool{
	guidname.IdentifierEndorsementSportsmanship: false,
	guidname.IdentifierEndorsementGoodTeammate:  true,
	guidname.IdentifierEndorsementShotCaller:    true,
}

func registerEndorsements(s *lobby.Server) {
	s.Router.AddFanOut(jamgroups.EndorsementsOut, endorseID, endorse)
}

// matchPlayed files a player's result for the endorsements after the match, and forgets the matches whose time to endorse is
// over. The caller holds the state lock.
func matchPlayed(s *lobby.Server, ev gamehost.Result, now time.Time) {
	for id, m := range s.Finished {
		if now.Sub(m.At) >= accounts.EndorseWithin*time.Second {
			delete(s.Finished, id)
		}
	}
	m := s.Finished[ev.Match]
	if m.Players == nil {
		m = lobby.FinishedMatch{At: now, Players: map[uint64]lobby.FinishedPlayer{}}
	}
	if !endorsementsOn(s, endorsementCard(ev.Card, ev.RulesCard)) {
		m.NoEndorsements = true
	}
	m.Players[ev.Account] = lobby.FinishedPlayer{Played: ev.Played, Team: ev.Team}
	s.Finished[ev.Match] = m
}

// endorsementsOn is the card's m_endorsementsEnabled; without a matchmaker every card has it.
func endorsementsOn(s *lobby.Server, card uint64) bool {
	return s.Matchmaker == nil || s.Matchmaker.Endorsements(card)
}

// endorsementCard is the match's queue card, else the card whose rules it played (a While You Wait room has none of its own).
func endorsementCard(card, rulesCard uint64) uint64 {
	if card != 0 {
		return card
	}
	return rulesCard
}

// lastMatch is the latest match the account played whose results came within accounts.EndorseWithin.
func lastMatch(s *lobby.Server, account uint64, now time.Time) (gamehost.MatchID, lobby.FinishedMatch, bool) {
	var best gamehost.MatchID
	var found lobby.FinishedMatch
	ok := false
	for id, m := range s.Finished {
		if _, in := m.Players[account]; !in || now.Sub(m.At) >= accounts.EndorseWithin*time.Second {
			continue
		}
		if !ok || m.At.After(found.At) {
			best, found, ok = id, m, true
		}
	}
	return best, found, ok
}

// endorse is 52100: the player endorses another of its last match. The lobby checks again what the client checked, takes the
// endorsement into both profiles and answers 52000; the target, when online, gets its new record (52002), the notice (52003)
// and its level when it changed (52004).
func endorse(sess *lobby.Session, value jamcodec.Message) {
	s := sess.Server
	giver := sess.Account()
	now := s.Now()
	targetID := jamcodec.UintAt(jamcodec.MessageAt(value, "+0x78"), "+0x0")
	category := jamcodec.UintAt(value, "+0xB0")
	key := jamcodec.MessageAt(value, "+0xA0")
	requested := gamehost.MatchID{int64(jamcodec.UintAt(key, "+0x0")), int64(jamcodec.UintAt(key, "+0x8"))}
	match, finished, _ := lastMatch(s, giver.ID, now)
	target, why := endorsable(s, giver, targetID, category, requested, match, finished, now)
	if target == nil {
		sess.Logf("[<<<] Endorsement of %X refused: %s", targetID, why)
		sess.Send(jamgroups.Endorsements, 52000, content.EndorsementAnswer(value, now.Unix(), false))
		return
	}
	levelBefore := target.Profile.EndorsementLevel()
	gift := accounts.EndorsementGiven{
		Account: target.ID, Match: match, Category: accounts.GUID(category), Time: now.Unix(),
	}
	matchOpen := func(id gamehost.MatchID) bool {
		match := s.Finished[id]
		_, played := match.Players[giver.ID]
		return played && now.Sub(match.At) < accounts.EndorseWithin*time.Second
	}
	if err := saveEndorsement(giver, target, gift, matchOpen); err != nil {
		sess.Warnf("[!] Endorsement of %X could not be saved: %v", targetID, err)
		sess.Send(jamgroups.Endorsements, 52000, content.EndorsementAnswer(value, now.Unix(), false))
		return
	}
	sess.Send(jamgroups.Endorsements, 52000, content.EndorsementAnswer(value, now.Unix(), true))
	name, _ := guidname.Name(category)
	level := target.Profile.EndorsementLevel()
	sess.Logf("[<<<] Endorsed %s (%s): score %.1f, level %d", target.Name, name, target.Profile.EndorsementScore,
		level)
	if other := s.SessionOf(target.ID); other != nil {
		if level != levelBefore {
			// 52004 compares against the level that 52002 replaces.
			other.Send(jamgroups.Endorsements, 52004, content.EndorsementLevel(target.Profile))
		}
		other.Send(jamgroups.Endorsements, 52002, content.EndorsementRecord(target.Profile, content.IdentityFor(target.ID)))
		other.Send(jamgroups.Endorsements, 52003, content.EndorsementReceived(jamcodec.ID16(giver.ID), category))
	}
	var skip uint64
	if level == levelBefore {
		skip = giver.ID // 52000 already updates the giver's cached category count.
	}
	refreshRecentEndorsementBadges(s, target.ID, skip, now)
}

func saveEndorsement(giver, target *accounts.Account, gift accounts.EndorsementGiven, matchOpen func(gamehost.MatchID) bool) error {
	given := slices.Clone(giver.Profile.EndorsementsGiven)
	giver.Profile.GiveEndorsement(gift, matchOpen)
	if err := giver.Save(); err != nil {
		giver.Profile.EndorsementsGiven = given
		return fmt.Errorf("save sender: %w", err)
	}

	received, score := maps.Clone(target.Profile.Endorsed), target.Profile.EndorsementScore
	target.Profile.ReceiveEndorsement(uint64(gift.Category))
	if err := target.Save(); err != nil {
		target.Profile.Endorsed, target.Profile.EndorsementScore = received, score
		giver.Profile.EndorsementsGiven = given
		err = fmt.Errorf("save recipient: %w", err)
		if rollback := giver.Save(); rollback != nil {
			err = errors.Join(err, fmt.Errorf("restore sender: %w", rollback))
		}
		return err
	}
	return nil
}

// endorsable is the account the giver may endorse in a category now, or nil and why not.
func endorsable(s *lobby.Server, giver *accounts.Account, targetID, category uint64, requested, match gamehost.MatchID, finished lobby.FinishedMatch, now time.Time) (*accounts.Account, string) {
	needsTeammate, valid := endorsementNeedsTeammate[category]
	if !valid {
		return nil, "not a category"
	}
	if targetID == giver.ID {
		return nil, "the giver itself"
	}
	giving, inMatch := finished.Players[giver.ID]
	if !inMatch {
		return nil, "the giver completed no match in the last hour"
	}
	if requested != match || requested == (gamehost.MatchID{}) {
		return nil, "not the giver's last match"
	}
	if finished.NoEndorsements {
		return nil, "the match's card has endorsements off"
	}
	targetPlayer, in := finished.Players[targetID]
	switch {
	case playedMS(giving.Played) <= minEndorsementPlayedMS:
		return nil, "the giver played no more than a minute"
	case !in:
		return nil, "not in the giver's last match"
	case playedMS(targetPlayer.Played) < minEndorsementPlayedMS:
		return nil, "played less than a minute of the match"
	case needsTeammate && (giving.Team == 0 || giving.Team != targetPlayer.Team):
		return nil, "this category requires a teammate"
	case giver.Profile.HasEndorsedInMatch(targetID, match):
		return nil, "already endorsed this player in the match"
	case giver.Profile.GivenInMatch(match) >= accounts.EndorsementsPerMatch:
		return nil, "the match's endorsements are used"
	}
	if last, ok := giver.Profile.LastEndorsed(targetID); ok && now.Unix()-last < accounts.EndorseAgainAfter {
		return nil, "endorsed by the giver less than 12 hours ago"
	}
	var target *accounts.Account
	if other := s.SessionOf(targetID); other != nil {
		target = other.Account()
	} else if s.Accounts != nil {
		target, _ = s.Accounts.ByID(targetID)
	}
	if target == nil || target.Virtual {
		return nil, "no such account"
	}
	if friendOf(giver, target) {
		return nil, "the giver's friend"
	}
	return target, ""
}

func playedMS(seconds float64) uint64 { return uint64(max(0, seconds) * 1000) }
