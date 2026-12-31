// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"fmt"
	"math"
	"slices"
	"time"
)

// Forever is the end of a sanction that does not end.
const Forever = math.MaxInt64

// Silenced reports whether the player is silenced at now: its chat is refused but in its group and to its friends.
func (p *Profile) Silenced(now time.Time) bool {
	return p.SilencedUntil > now.Unix()
}

// LeaveRules are the penalties for leaving competitive matches early, counted per competitive season.
type LeaveRules struct {
	// Suspensions are the competitive suspension of each leave of a season in turn; the leave after the last bans the
	// player from competitive play for the rest of the season.
	Suspensions []time.Duration
	Forgiven    int           // competitive matches played to their result that take one leave of the season back
	RatingLoss  int           // the skill rating a leave costs, with the match counted as a loss
	SafeLeave   time.Duration // how long after a teammate left the rest of its team may leave without a leave counted
}

// DefaultLeaveRules are the ladder players measured on retail after patch 1.52 (15 minutes, 1 hour, 8 hours, 20 hours, then
// the season), the rating they report a leave cost, and a safe leave a minute after a teammate left (retail's own sentence
// 07C/7ED9 names no time). Forgiven is this server's value: no source gives one.
var DefaultLeaveRules = LeaveRules{
	Suspensions: []time.Duration{15 * time.Minute, time.Hour, 8 * time.Hour, 20 * time.Hour},
	Forgiven:    10,
	RatingLoss:  50,
	SafeLeave:   time.Minute,
}

// compSeason starts the counts of a season the player has not played in: the leaves of the season before end with it.
func (p *Profile) compSeason(season int) {
	if p.CompSeason != season {
		p.CompSeason, p.CompLeaves, p.CompCompleted = season, 0, 0
	}
}

// CompetitiveLeave counts a competitive match the player left early in the season: the suspension of that leave's step
// of the rules' ladder from now, or past the ladder's end a ban for the season. It returns the suspension, 0 for the ban.
func (p *Profile) CompetitiveLeave(rules LeaveRules, season int, now time.Time) time.Duration {
	p.compSeason(season)
	p.CompLeaves++
	p.CompCompleted = 0
	if p.CompLeaves > len(rules.Suspensions) {
		p.CompBanSeason = season
		return 0
	}
	suspension := rules.Suspensions[p.CompLeaves-1]
	p.CompSuspended = max(p.CompSuspended, now.Add(suspension).Unix())
	return suspension
}

// CompetitiveCompleted counts a competitive match the player played to its result in the season: every rules.Forgiven of
// them since the last leave take one leave back. It reports whether this one did.
func (p *Profile) CompetitiveCompleted(rules LeaveRules, season int) bool {
	p.compSeason(season)
	if p.CompLeaves == 0 {
		return false
	}
	p.CompCompleted++
	if p.CompCompleted < rules.Forgiven {
		return false
	}
	p.CompLeaves, p.CompCompleted = p.CompLeaves-1, 0
	return true
}

// CompetitiveBlocked reports whether the player may not play competitive in the season at now: its suspension runs, or it
// is banned for the season.
func (p *Profile) CompetitiveBlocked(season int, now time.Time) bool {
	return p.CompBanSeason == season || p.CompSuspended > now.Unix()
}

// A Letter is one of the client's own letters (a warning, a thanks for a report) that the player has not read yet. The
// client shows each at its login, one after another, and its OK removes it (ReadLetter).
type Letter struct {
	ID   uint64 `json:"id"`   // the server's number of the letter, which the client's OK names
	Type uint64 `json:"type"` // the letter's 0EB asset (content.LetterTypes)
	Sent int64  `json:"sent"` // Unix time it was given
}

// MaxLetters is the most letters a profile keeps unread.
const MaxLetters = 16

// AddLetter gives the player a letter of the type, sent at now, and returns its id. The id is the time in milliseconds
// (exact in a JSON reader's float), so a late OK of a letter read before does not name a new one. A letter of a type the
// player has not read yet is not given twice, as the client's letters allow no duplicate.
func (p *Profile) AddLetter(typ uint64, now time.Time) (uint64, error) {
	id := uint64(now.UnixMilli())
	for _, l := range p.Letters {
		if l.Type == typ {
			return 0, fmt.Errorf("a letter of this type is not read yet (id %d)", l.ID)
		}
		id = max(id, l.ID+1)
	}
	if len(p.Letters) >= MaxLetters {
		return 0, fmt.Errorf("%d letters are not read yet", len(p.Letters))
	}
	p.Letters = append(p.Letters, Letter{ID: id, Type: typ, Sent: now.Unix()})
	return id, nil
}

// ReadLetter removes the letter of that id and type the player read, and reports whether it had it.
func (p *Profile) ReadLetter(id, typ uint64) bool {
	n := len(p.Letters)
	p.Letters = slices.DeleteFunc(p.Letters, func(l Letter) bool { return l.ID == id && l.Type == typ })
	return len(p.Letters) < n
}
