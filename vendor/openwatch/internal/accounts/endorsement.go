// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import (
	"math"
	"slices"
	"sort"

	"openwatch/internal/catalog"
	"openwatch/internal/gamehost"
	"openwatch/internal/guid"
)

// Endorsement settings: starting score, maximum score, cooldown before endorsing the same player again,
// match expiration window, minimum match time played, and maximum endorsements per match.
const (
	EndorsementBaseScore   = 15.0
	EndorsementMaxScore    = 400.0
	EndorseAgainAfter      = 43200
	EndorseWithin          = 3600
	EndorseMinPlayed       = 60
	EndorsementsPerMatch   = 3
	endorsementScoreOfGift = 1.0 // Server policy: the client endorsement settings do not specify points per gift.
	// EndorsementRewardUnlock is STUUnlock_LootBox 0x0250000000001B09 from 054/0x168 m_levels[2..5].m_streakRewardUnlocks
	// (the generic loot box, m_lootboxType 11, name 0x0DE000000000932C).
	EndorsementRewardUnlock uint64 = 0x0250000000001B09
	// EndorsementStreakMinGames is 054/0x168 m_streakData.m_minNumGamesPlayed.
	EndorsementStreakMinGames = 10
	// EndorsementStreakInterval uses a fixed 336-hour server interval, the midpoint of the client's 264–408 h window.
	EndorsementStreakInterval int64 = 336 * 3600
)

// endorsementLevels are the record's m_levels in order (level 0 to 5): the score each level starts at
// (m_endorsementScoreRequired), the score change per queue match (m_decayRate / m_competitiveDecayRate), the score a
// match left early takes away (m_leaverPenalty / m_competitiveLeaverPenalty), and the count of 0250000000001B09
// entries in m_streakRewardUnlocks.
var endorsementLevels = []struct {
	score, decay, leaverPenalty, compDecay, compLeaverPenalty float64
	streakBoxes                                               int
}{
	{0, 0.5, 0, 0.5, 0, 0},
	{EndorsementBaseScore, -0.1, 1.5, -0.1, 5, 0},
	{40, -0.2, 3, -0.2, 10, 1},
	{100, -0.4, 4.5, -0.4, 15, 2},
	{180, -0.8, 6, -0.8, 20, 3},
	{300, -0.8, 7.5, -0.8, 25, 4},
}

// EndorsementGiven is an endorsement the player gave: to whom, in which match, in which category and when (Unix seconds).
type EndorsementGiven struct {
	Account  uint64           `json:"account"`
	Match    gamehost.MatchID `json:"match"`
	Category GUID             `json:"category"`
	Time     int64            `json:"time"`
}

// EndorsementLevel is the level of the player's endorsement score, with an OpenWatch minimum of 1.
func (p *Profile) EndorsementLevel() int {
	for level := len(endorsementLevels) - 1; level > 1; level-- {
		if p.EndorsementScore >= endorsementLevels[level].score {
			return level
		}
	}
	return 1
}

// EndorsedCount is how many endorsements of a category the player received.
type EndorsedCount struct {
	Category uint64
	Count    int
}

// EndorsedCounts are the endorsements the player received, by category, in category order.
func (p *Profile) EndorsedCounts() []EndorsedCount {
	out := make([]EndorsedCount, 0, len(p.Endorsed))
	for key, n := range p.Endorsed {
		if g, err := guid.Parse(key); err == nil {
			out = append(out, EndorsedCount{g, n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Category < out[j].Category })
	return out
}

// GivenInMatch is how many endorsements the player gave in a match.
func (p *Profile) GivenInMatch(match gamehost.MatchID) int {
	n := 0
	for _, g := range p.EndorsementsGiven {
		if g.Match == match {
			n++
		}
	}
	return n
}

// HasEndorsedInMatch reports whether the player already endorsed the account in this match.
func (p *Profile) HasEndorsedInMatch(account uint64, match gamehost.MatchID) bool {
	for _, g := range p.EndorsementsGiven {
		if g.Account == account && g.Match == match {
			return true
		}
	}
	return false
}

// LastEndorsed is when the player last endorsed an account (Unix seconds), and whether it ever did.
func (p *Profile) LastEndorsed(account uint64) (int64, bool) {
	var last int64
	found := false
	for _, g := range p.EndorsementsGiven {
		if g.Account == account && (!found || g.Time > last) {
			last, found = g.Time, true
		}
	}
	return last, found
}

// GiveEndorsement files the gift and drops entries whose cooldown ended and whose match is closed for endorsements.
func (p *Profile) GiveEndorsement(g EndorsementGiven, matchOpen func(gamehost.MatchID) bool) {
	cutoff := g.Time - EndorseAgainAfter
	p.EndorsementsGiven = slices.DeleteFunc(p.EndorsementsGiven, func(given EndorsementGiven) bool {
		return given.Time <= cutoff && !matchOpen(given.Match)
	})
	p.EndorsementsGiven = append(p.EndorsementsGiven, g)
}

// ReceiveEndorsement counts an endorsement the player received in a category and adds it to the score.
func (p *Profile) ReceiveEndorsement(category uint64) {
	if p.Endorsed == nil {
		p.Endorsed = map[string]int{}
	}
	p.Endorsed[guid.Format(category)]++
	p.addEndorsementScore(endorsementScoreOfGift)
}

// endorsementMatchMode applies the queue's decay or leaver penalty for the player's endorsement level.
func (p *Profile) endorsementMatchMode(left, ranked bool) {
	l := endorsementLevels[p.EndorsementLevel()]
	change := l.decay
	if ranked {
		change = l.compDecay
	}
	if left {
		if ranked {
			change -= l.compLeaverPenalty
		} else {
			change -= l.leaverPenalty
		}
	}
	p.addEndorsementScore(change)
	if !left {
		p.EndorsementMatches++
	}
}

// ClaimEndorsementReward grants the periodic endorsement streak boxes (054/0x168 m_streakData +
// m_levels[level].m_streakRewardUnlocks) when the player is at least endorsement level 2, has completed at least
// EndorsementStreakMinGames queue matches since the last reward, and EndorsementStreakInterval has elapsed since
// LastEndorsementReward (or no reward has been granted yet).
func (p *Profile) ClaimEndorsementReward(nowUnix int64) (boxes []catalog.Box, unlocks []uint64) {
	lvl := p.EndorsementLevel()
	if lvl < 0 || lvl >= len(endorsementLevels) {
		return nil, nil
	}
	count := endorsementLevels[lvl].streakBoxes
	if count <= 0 || p.EndorsementMatches < EndorsementStreakMinGames {
		return nil, nil
	}
	if p.LastEndorsementReward > 0 && nowUnix-p.LastEndorsementReward < EndorsementStreakInterval {
		return nil, nil
	}
	// Deposit a standard box for each generic reward unlock displayed by the client.
	boxes = p.AddBoxes(catalog.BoxTypes[0].ID, count)
	unlocks = make([]uint64, count)
	for i := range unlocks {
		unlocks[i] = EndorsementRewardUnlock
	}
	p.LastEndorsementReward = nowUnix
	p.EndorsementMatches = 0
	return boxes, unlocks
}

func (p *Profile) addEndorsementScore(change float64) {
	score := max(p.EndorsementScore, EndorsementBaseScore)
	p.EndorsementScore = normalizeEndorsementScore(min(max(score+change, EndorsementBaseScore), EndorsementMaxScore))
}

func normalizeEndorsementScore(score float64) float64 {
	// Changes are in tenths. Round only floating-point drift so other saved fractions keep their value.
	rounded := math.Round(score*10) / 10
	if math.Abs(score-rounded) < 1e-8 {
		return rounded
	}
	return score
}

// EndorsementScoreOf is the score at which a level starts.
func EndorsementScoreOf(level int) float64 {
	return endorsementLevels[min(max(level, 0), len(endorsementLevels)-1)].score
}
