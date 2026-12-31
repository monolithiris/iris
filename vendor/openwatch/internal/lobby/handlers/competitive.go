// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

import (
	"context"
	"fmt"
	"slices"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/lobby"
	"openwatch/internal/progression"
	"openwatch/internal/services"
	"openwatch/internal/tasks"
)

// Leaving competitive matches early (lobby.Settings.LeaveRules). A player who leaves a competitive match before its result
// (Leave in the leave dialog, 52902 or 21801), or whose game drops out of it, loses it: one match more and RatingLoss less
// in the queue it played (content.Lose), and the season's next step of the ladder (accounts.Profile.CompetitiveLeave): a
// competitive suspension, and past the ladder's end a ban for the season. A drop only counts if the player fails to rejoin. Once a
// teammate has left, the rest of its team may leave SafeLeave later with the loss alone. A player the server took out of a
// match without a result (match.end) has not left it. Each match played to its result counts towards forgiving a leave.
// While the player is suspended or banned, its competitive cards show the time left (content.Ranked) and the lobby refuses
// its party those queues (competitiveRefused).

// The client's own texts for a queue refused for a suspension, 07C/479E and C85E.
const (
	suspendedText      = "Unable to play while suspended or banned."
	suspendedGroupText = "Unable to play while group member is suspended or banned"
	noShowText         = "Your game could not connect to your last match. Restart the game and start the Practice Range. Once it loads, you can queue again."
	seatWaitsText      = "Your game is still connecting to your last match. Wait a minute, then queue again."
	seatWaitsGroupText = "A player in your group is still connecting to their last match. Wait a minute, then queue again."
	noShowGroupText    = "A player in your group could not connect to their last match. They must load into the Practice Range before your group can queue."
	roleRefusedText    = "Your group has more players for one role than a team takes (2 of each). Pick more roles and queue again."
)

// CompetitiveLevel is the level that unlocks competitive play for every party member (07C/7FDD).
const CompetitiveLevel = 25

// askedToLeave notes that the player asked to leave its match. The caller holds the state lock.
func askedToLeave(s *lobby.Server, account uint64, match gamehost.MatchID) {
	l := s.RankedLeaves[account]
	if l.Match != match {
		l = lobby.RankedLeave{Match: match}
	}
	l.Asked = true
	s.RankedLeaves[account] = l
}

// competitiveMatch reports whether the match is on a competitive card and still played, as the game server has it; a match
// the server cannot answer for counts as one, so a refusal it decides is the safe one. A match whose game is over is not:
// its end screen offers "Leave as group" in competitive too, and leaving it then is no leave (live 2026-12-06, match 1324:
// the leader's group leave 6 s after the post-game cards was refused and the party stayed). The caller holds the state lock.
func competitiveMatch(ctx context.Context, s *lobby.Server, account *accounts.Account, match gamehost.MatchID) bool {
	matches, err := s.Game.Snapshot(ctx)
	if err != nil {
		return true
	}
	for _, m := range matches {
		if m.Match == match {
			_, _, _, ranked := s.Content.Ranked.Rank(account.Profile, m.Card, 0)
			return ranked && !m.Over
		}
	}
	return false
}

// competitiveLeft is GameLeft's part for the leave penalties: a competitive match played to its result counts towards
// forgiveness, and one left early is a leave. The player's profile is reached without its session too, so a game closed
// on its way out of the match is counted. The caller holds the state lock.
func competitiveLeft(s *lobby.Server, ev gamehost.Left, drop *lobby.Rejoin) {
	l, ok := s.RankedLeaves[ev.Account]
	if ok && l.Match == ev.Match {
		delete(s.RankedLeaves, ev.Account)
	} else {
		l = lobby.RankedLeave{}
	}
	if !ev.Ranked || ev.Card == 0 {
		return
	}
	account, err := s.Accounts.ByID(ev.Account)
	if err != nil || account == nil || account.Virtual {
		return
	}
	rules, now := s.Settings.LeaveRules, s.Now()
	leftAt := now
	if drop != nil {
		leftAt = drop.At
	}
	if ev.Cancelled {
		if l.Asked || drop != nil { // nothing for this player, but its team plays on without it when an enemy comes back
			safeForTeammates(s, ev, leftAt.Add(rules.SafeLeave))
		}
		return
	}
	ranked := s.Content.Ranked
	season := ranked.Current().Number
	playedSeason, knownSeason := ranked.SeasonForCard(ev.Card)
	p := account.Profile
	completed := progression.Resulted(p, ev.Match)
	if (!completed && !l.Asked && drop == nil) || !progression.NoteRankedExit(p, ev.Match) {
		return
	}
	if !completed {
		safeForTeammates(s, ev, leftAt.Add(rules.SafeLeave))
	}
	var what string
	switch {
	case knownSeason && playedSeason.Number != season:
		what = fmt.Sprintf("finished playing a match of season %d", playedSeason.Number)
	case completed:
		what = fmt.Sprintf("played to its result (%d since the last leave)", p.CompCompleted+1)
		if p.CompetitiveCompleted(rules, season) {
			what = "played to its result: one leave of the season is forgiven"
		}
	default:
		role, _ := content.RoleGUID(ev.Role)
		if queue := ranked.Queue(p, ev.Card, role); queue != "" {
			ranked.Lose(p, queue, rules.RatingLoss)
		}
		safe := safeToLeave(s, ev, now)
		if drop != nil {
			safe = drop.Safe
		} else if !l.SafeFrom.IsZero() && !now.Before(l.SafeFrom) {
			safe = true
		}
		if safe {
			what = "left after a teammate: a loss, no leave counted"
		} else {
			if suspension := p.CompetitiveLeave(rules, season, now); suspension > 0 {
				what = fmt.Sprintf("left early (leave %d of the season): a loss, suspended for %v", p.CompLeaves, suspension)
			} else {
				what = fmt.Sprintf("left early (leave %d of the season): a loss, banned for the season", p.CompLeaves)
			}
		}
	}
	if err := account.Save(); err != nil {
		s.Log.Warnf("[MM] Saving %s failed: %v", account.Name, err)
	}
	s.PushProfile(account, nil)
	s.Log.Infof("[MM] %s, competitive %s: %s", account.Name, ev.Match.Label(), what)
}

func safeToLeave(s *lobby.Server, ev gamehost.Left, now time.Time) bool {
	l := s.RankedLeaves[ev.Account]
	if l.Match == ev.Match && !l.SafeFrom.IsZero() && !now.Before(l.SafeFrom) {
		return true
	}
	for account, drop := range s.Rejoins {
		if account != ev.Account && drop.Match == ev.Match && drop.Team == ev.Team &&
			!now.Before(drop.At.Add(s.Settings.LeaveRules.SafeLeave)) {
			return true
		}
	}
	return false
}

// safeForTeammates lets the teammates of a player who left a competitive match leave it without a leave counted from a
// time on, unless an earlier leave of their team already did. A teammate whose game dropped has it too, for when it is back
// (Rejoin Match). The caller holds the state lock.
func safeForTeammates(s *lobby.Server, ev gamehost.Left, from time.Time) {
	schedule := false
	teammates := s.Social.TeamMembers(matchKey(ev.Match), ev.Team, nil)
	for account, drop := range s.Rejoins {
		if account != ev.Account && drop.Match == ev.Match && drop.Team == ev.Team {
			teammates = append(teammates, account)
		}
	}
	for _, teammate := range teammates {
		l := s.RankedLeaves[teammate]
		if l.Match != ev.Match {
			l = lobby.RankedLeave{Match: ev.Match}
		}
		if l.SafeFrom.IsZero() || from.Before(l.SafeFrom) {
			l.SafeFrom = from
			schedule = schedule || !l.SafeNoticeIssued
		}
		s.RankedLeaves[teammate] = l
	}
	if schedule {
		noticeSafeLeaveAt(s, ev, from)
	}
}

func noticeSafeLeaveAt(s *lobby.Server, ev gamehost.Left, from time.Time) {
	if ev.Team < 0 || s.Game == nil {
		return
	}
	time.AfterFunc(max(0, from.Sub(s.Now())), func() {
		tasks.Contain(s.Log, "the competitive safe leave timer", func() {
			s.LockState()
			defer s.UnlockState()
			if s.Context().Err() == nil {
				noticeSafeLeave(s, ev, from)
			}
		})
	})
}

func noticeSafeLeave(s *lobby.Server, ev gamehost.Left, from time.Time) {
	now := s.Now()
	if now.Before(from) || s.Game == nil {
		return
	}
	drop, dropped := s.Rejoins[ev.Account]
	dropped = dropped && drop.Match == ev.Match && drop.Team == ev.Team &&
		!now.Before(drop.At.Add(s.Settings.LeaveRules.SafeLeave))
	members := s.Social.TeamMembers(matchKey(ev.Match), ev.Team, nil)
	recipients := slices.DeleteFunc(members, func(account uint64) bool {
		l := s.RankedLeaves[account]
		known := l.Match == ev.Match
		safe := known && !l.SafeFrom.IsZero() && !now.Before(l.SafeFrom)
		return account == ev.Account || known && l.SafeNoticeIssued || !safe && !dropped
	})
	if len(recipients) == 0 {
		return
	}
	ctx, cancel := hostContext(s)
	defer cancel()
	sent, err := s.Game.NotifySafeLeave(ctx, ev.Match, ev.Account, ev.Team, recipients)
	if err != nil {
		s.Log.Warnf("[MM] Safe leave notice for %s: %v", ev.Match.Label(), err)
		// A timed-out host call can have sent the notice before its reply arrived.
		sent = recipients
	}
	for _, account := range sent {
		l := s.RankedLeaves[account]
		if l.Match != ev.Match {
			l = lobby.RankedLeave{Match: ev.Match}
		}
		// A player who was told it is safe keeps that protection if the leaver comes back later.
		if l.SafeFrom.IsZero() || from.Before(l.SafeFrom) {
			l.SafeFrom = from
		}
		l.SafeNoticeIssued = true
		s.RankedLeaves[account] = l
	}
}

// competitiveRefused refuses a competitive card to a party under CompetitiveLevel or too far apart in SR (the client greys
// the card out, so no line is sent), or with a member suspended or banned (each member is told why). The caller takes the
// party out of the queue.
func competitiveRefused(s *lobby.Server, party *services.Party, card uint64) bool {
	if _, _, _, ranked := s.Content.Ranked.Rank(party.Leader.Profile, card, 0); !ranked {
		return false
	}
	var young []string
	for _, member := range party.Members {
		if member.Profile.Level < CompetitiveLevel {
			young = append(young, member.Name)
		}
	}
	if len(young) > 0 {
		s.Log.Infof("[MM] %s's party (%d) is refused card 0x%X: under level %d: %v", party.Leader.Name, len(party.Members), card,
			CompetitiveLevel, young)
		return true
	}
	if low, high, limit, ok := groupSpread(s, party, card); ok && high-low > limit {
		s.Log.Infof("[MM] %s's party (%d) is refused card 0x%X: skill ratings %d to %d, more than %d apart", party.Leader.Name,
			len(party.Members), card, low, high, limit)
		return true
	}
	season, now := s.Content.Ranked.Current().Number, s.Now()
	var blocked []uint64
	for _, member := range party.Members {
		if member.Profile.CompetitiveBlocked(season, now) {
			blocked = append(blocked, member.ID)
		}
	}
	if len(blocked) == 0 {
		return false
	}
	for _, member := range party.Members {
		text := suspendedGroupText
		if slices.Contains(blocked, member.ID) {
			text = suspendedText
		}
		s.Tell(member.ID, text)
	}
	s.Log.Infof("[MM] %s's party (%d) is refused card 0x%X: %d of its members may not play competitive", party.Leader.Name,
		len(party.Members), card, len(blocked))
	return true
}

// GroupRange is the SR spread a group may have, by its highest tier (07C/4CBF, 4CC0, 756B: 1000, 500 Master, 350 Grandmaster).
func GroupRange(tier int) int {
	switch {
	case tier >= 6:
		return 350
	case tier == 5:
		return 500
	}
	return 1000
}

// groupSpread repeats the client's group check (07C/7FDE) for a client that skips it. A member in placements does not
// count, as in the client. ok is false with fewer than two ratings.
func groupSpread(s *lobby.Server, party *services.Party, card uint64) (low, high, limit int, ok bool) {
	r := s.Content.Ranked
	n := 0
	add := func(p *accounts.Profile, role uint64) {
		p = r.SeasonView(p)
		queue := r.Queue(p, card, role)
		if queue == "" || r.Placing(p, queue) {
			return
		}
		rating := content.RatingOf(p, queue)
		if n == 0 || rating < low {
			low = rating
		}
		if n == 0 || rating > high {
			high = rating
		}
		n++
	}
	byRole := s.Content.Arcade.HasRoles(card) // party.Roles may be left from an earlier role screen
	for _, member := range party.Members {
		roles := party.Roles[member.ID]
		if !byRole || len(roles) == 0 {
			add(member.Profile, 0)
			continue
		}
		for _, number := range roles {
			if guid, known := content.RoleGUID(int(number)); known {
				add(member.Profile, guid)
			}
		}
	}
	return low, high, GroupRange(content.Tier(high)), n >= 2
}
