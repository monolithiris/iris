// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"slices"

	"openwatch/internal/accounts"
	"openwatch/internal/jamgroups"
	"openwatch/internal/skill"
)

// The post-match screen reads 36301 for SR changes, tier icons, and placement pins (using 36302 +0x28 and +0x114).
// Points earned are displayed as 24308 minus 36301 +0x70, so 36302, 36300, and 24308 must be sent before 36301,
// all before 24304.

// RatedSeat is a seat of a rated match at match start: Mine and Theirs are the team average hidden ratings.
type RatedSeat struct {
	Key          string
	Card, Role   uint64
	Mine, Theirs float64
}

// Competitive points a competitive match pays (retail 2019 to 2022: 15 a win, 5 a draw, none for a loss).
const (
	PointsWin  = 15
	PointsDraw = 5
	// MaxPoints is the "/6,000" the end page draws. A match never lowers a balance above it (an operator's grant).
	MaxPoints = 6000
)

func earn(balance, points int) int { return max(balance, min(MaxPoints, balance+points)) }

// RatingChange is what a competitive match changed in a queue; Before and After are 0 while placements run.
type RatingChange struct {
	Queue                 string
	Card, Role            uint64
	Before, After         int
	TierBefore, TierAfter int
	PlaceBefore           int
	PointsBefore          int
	Placement, Placed     bool
	MMRBefore, MMRAfter   float64
}

// ApplyMatch applies a rated match outcome (0 loss, 1 win, 2 draw) and returns any visible rating change.
func (r *Ranked) ApplyMatch(p *accounts.Profile, seat RatedSeat, outcome int) *RatingChange {
	if seat.Key == "" {
		return nil
	}
	queue := seat.Key
	competitive := slices.Contains(QueueNames, queue)
	pointsBefore := p.CompPoints
	if competitive {
		switch outcome {
		case 1:
			p.CompPoints = earn(p.CompPoints, PointsWin)
		case 2:
			p.CompPoints = earn(p.CompPoints, PointsDraw)
		}
	}
	season, known := r.SeasonForCard(seat.Card)
	pastSeason := known && season.Number != r.Current().Number
	required := 0
	if competitive {
		if pastSeason {
			record, ok := r.Record(seat.Card)
			required = record.Numbers[0x114]
			if p.RatedSeason != season.Number || !ok || required < 1 {
				return nil
			}
		} else {
			r.Roll(p)
			required = r.PlacementsOf(queue)
		}
	} else if pastSeason {
		return nil
	}
	before := MMR(p, seat.Key)
	after := before.Update(seat.Mine, seat.Theirs, outcome)
	SetMMR(p, seat.Key, after)
	if !competitive {
		return nil
	}
	ch := &RatingChange{Queue: queue, Card: seat.Card, Role: seat.Role, PointsBefore: pointsBefore,
		MMRBefore: before.Mu, MMRAfter: after.Mu}
	if ch.Card == 0 {
		ch.Card = r.CardOf(queue)
	}
	ch.Placement = isPlacing(p, queue, required)
	if !ch.Placement {
		ch.Before = RatingOf(p, queue)
		ch.TierBefore = ShownTier(p, queue, ch.Before)
		if !pastSeason {
			ch.PlaceBefore = r.Places(p)[queue]
		}
	}
	if p.Matches == nil {
		p.Matches = map[string]int{}
	}
	if p.Wins == nil {
		p.Wins = map[string]int{}
	}
	p.Matches[queue] = min(MaxMatches, MatchesOf(p, queue)+1)
	if outcome == 1 {
		p.Wins[queue]++
	}
	if ch.Placement {
		p.Placements = appendCode(p.Placements, queue, PlacementCode(outcome))
		if !isPlacing(p, queue, required) {
			setRating(p, queue, skill.Placed(after))
			ch.Placed = true
		}
	} else {
		setRating(p, queue, skill.ClampSR(ch.Before+skill.SRChange(ch.Before, after, seat.Mine, seat.Theirs, outcome)))
		if Tier(RatingOf(p, queue)) >= ch.TierBefore {
			delete(p.TierHold, queue)
		} else {
			holdTier(p, queue, ch.TierBefore, RatingOf(p, queue), outcome)
		}
	}
	if pastSeason {
		return nil
	}
	if !isPlacing(p, queue, required) {
		ch.After = RatingOf(p, queue)
		ch.TierAfter = ShownTier(p, queue, ch.After)
	}
	return ch
}

// RatingMessages are 36302, 36300, 24308 and then 36301, the order the end screen needs.
func (c *Content) RatingMessages(p *accounts.Profile, ch *RatingChange, patched bool) []Msg {
	if ch == nil {
		return nil
	}
	out := c.rankedMessages(p, patched)
	out = append(out, Msg{jamgroups.ProgressionIn, 24308, Message{"+0x78": p.CompPoints}})
	return append(out, Msg{jamgroups.Ranked, 36301, MatchRating(ch)})
}

// MatchRating builds 36301, the post-match rating result. Setting +0x76 shows the max initial SR placement notice.
func MatchRating(ch *RatingChange) Message {
	record := Message{
		"+0x0": ch.Role, "+0x8": ch.Before, "+0xC": ch.After, "+0x18": ch.PlaceBefore,
		"+0x22": ch.TierBefore, "+0x23": ch.TierAfter,
	}
	return Message{"+0x78": Message{
		"+0x0": Message{"+0x0": Message{"+0x0": ch.Card}}, "+0x30": record, "+0x58": []any{},
		"+0x70": ch.PointsBefore, "+0x76": ch.Placed && ch.After >= skill.PlacementCap,
	}}
}
