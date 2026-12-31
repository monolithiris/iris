// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import "math/bits"

// Match experience and levels for the post-match summary (lobby message 24304).
//
// The server sends each level's XP cost in 24300 (+0x50) and in each 24304 level row (+0x00). Promotions occur every
// 100 levels, and levels from 100 onward cost 20,000 XP. Each level gained grants one standard loot box.
const (
	XPCompleted   = 250
	XPWin         = 500
	XPPerKSeconds = 4010 // experience per 1000 seconds played
	XPFirstWin    = 1500
	maxLevelCost  = 20000
)

// levelCosts are the costs of levels 1 to 19.
var levelCosts = [...]int{1500, 3000, 4500, 6000, 7500, 8500, 9500, 10500, 11500, 12500, 13500, 14500, 15500, 16500, 17500,
	18500, 19000, 19500, 20000}

// LevelCost is the experience a level takes to fill: never 0 (the client divides by it).
func LevelCost(level int) int {
	if level >= 1 && level <= len(levelCosts) {
		return levelCosts[level-1]
	}
	return maxLevelCost
}

// Outcome is how a match ended for a player.
type Outcome int

const (
	Loss Outcome = iota
	Win
	Draw
)

// MatchXP is what a match pays a player who saw it to its end: completion, a win, the seconds played and the first win of the
// day (day: the UTC day number). firstWin reports whether the first-win bonus was paid.
func (p *Profile) MatchXP(outcome Outcome, seconds float64, day int) (gain int, firstWin bool) {
	gain = XPCompleted + int(seconds*XPPerKSeconds/1000)
	if outcome == Win {
		gain += XPWin
		if p.FirstWinDay != day {
			gain += XPFirstWin
			firstWin = true
		}
	}
	return gain, firstWin
}

// LevelRow is one level a gain touched, as 24304's rows carry it: the level's cost, the experience the gain put into it, the
// experience it held before, and the level.
type LevelRow struct {
	Cost, Earned, Held, Level int
}

// SetLevel puts the profile at the start of a level, with the border the level shows. It reports whether that changed it.
func (p *Profile) SetLevel(level int) bool {
	if p.Level == level && p.Experience == 0 && p.FrameGUID == 0 {
		return false
	}
	p.Level, p.Experience, p.FrameGUID = level, 0, 0
	return true
}

// AddExperience adds a gain to the profile's level and experience and gives a standard box per level gained. It returns the
// rows of every level the gain touched (a gain that ends on a level's end adds an empty row for the next one) and the boxes.
func (p *Profile) AddExperience(gain int) (rows []LevelRow, boxes int) {
	if p.Level < 1 {
		p.Level = 1
	}
	if p.Experience < 0 || p.Experience >= LevelCost(p.Level) {
		p.Experience = 0
	}
	left := max(gain, 0)
	for {
		cost := LevelCost(p.Level)
		put := min(left, cost-p.Experience)
		rows = append(rows, LevelRow{Cost: cost, Earned: put, Held: p.Experience, Level: p.Level})
		left -= put
		if p.Experience+put < cost {
			p.Experience += put
			return rows, boxes
		}
		p.Level++
		p.Experience = 0
		boxes++
		if left == 0 {
			rows = append(rows, LevelRow{Cost: LevelCost(p.Level), Level: p.Level})
			return rows, boxes
		}
	}
}

// XPCustomDailyLimit is the maximum experience custom games pay an account in one UTC day.
// Setting 24304 +0x72 notifies the summary screen that the daily custom-game XP limit has been reached.
const XPCustomDailyLimit = 6000

// Modifiers are the facts about a player at the result that change what a match pays.
type Modifiers struct {
	Grouped       bool // played in a party of two or more: +20% ("+20%% Exp (Group Bonus)", 07C/45A5)
	ChronicLeaver bool // repeatedly left games: -75% ("-75%% Exp (Leaver Penalty)", 07C/4226; 07C/457F)
	CustomGame    bool // a custom game: paid up to XPCustomDailyLimit a day
}

// XPNotices are the 24304 summary screen notice flags: +0x70 happy hour bonus, +0x71 party bonus, and +0x72
// custom-game daily limit reached. Leaver status is computed separately from 20813 (see LeaverWindow).
type XPNotices struct {
	HappyHour, Group, CustomLimit bool
}

// ApplyModifiers turns a match's gain into what the player is paid: the group bonus and the leaver penalty as the summary's
// strings state them, then the custom-game daily limit (the day: the UTC day number).
func (p *Profile) ApplyModifiers(gain int, m Modifiers, day int) (int, XPNotices) {
	var n XPNotices
	if m.Grouped {
		gain += gain / 5
		n.Group = true
	}
	if m.ChronicLeaver {
		gain -= gain * 3 / 4
	}
	if m.CustomGame {
		if p.CustomXPDay != day {
			p.CustomXPDay, p.CustomXP = day, 0
		}
		gain = min(gain, max(XPCustomDailyLimit-p.CustomXP, 0))
		p.CustomXP += gain
		n.CustomLimit = p.CustomXP >= XPCustomDailyLimit
	}
	return gain, n
}

// Leaver meter parameters sent in lobby message 20813: +0x78 is the leave bitmask, +0x80 is the window size,
// +0x88 is the penalty threshold, and +0x90 is the warning threshold. The leave rate is popcount(+0x78) / +0x80.
const (
	LeaverWindow      = 20
	LeaverPenaltyRate = 0.3
	LeaverWarnRate    = 0.2
)

// RecordMatch puts a queue match into the leave history (left when the player left it before its result) and into the
// endorsement score. Competitive matches use RecordMatchMode(left, true).
func (p *Profile) RecordMatch(left bool) { p.RecordMatchMode(left, false) }

// RecordMatchMode records a completed or left queue match with non-competitive or competitive endorsement rates from
// 0CA/0x168. Completed matches count toward the periodic streak reward requirement (EndorsementStreakMinGames).
func (p *Profile) RecordMatchMode(left, ranked bool) {
	p.endorsementMatchMode(left, ranked)
	p.LeftGames <<= 1
	if left {
		p.LeftGames |= 1
	}
	p.LeftGames &= 1<<LeaverWindow - 1
}

// LeaveRate returns the fraction of matches in the window left early, matching 20813.
func (p *Profile) LeaveRate() float64 {
	return float64(bits.OnesCount64(p.LeftGames&(1<<LeaverWindow-1))) / LeaverWindow
}

// ChronicLeaver reports whether the leave rate meets or exceeds LeaverPenaltyRate (with a 0.004 tolerance).
func (p *Profile) ChronicLeaver() bool {
	return p.LeaveRate() > LeaverPenaltyRate-0.004
}
