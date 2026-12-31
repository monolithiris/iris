// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/skill"
)

// Retail demotion protection: the tier holds under its floor until a loss ends the fifth match under it; Master has none.
func TestDemotionProtection(t *testing.T) {
	r := newFixture(t).content.Ranked
	season := r.Current()
	p := &accounts.Profile{RatedSeason: season.Number, Ratings: map[string]int{"open": 2510}, Matches: map[string]int{"open": 40},
		Skill: map[string]skill.Rating{"open": {Mu: 2300, Sigma: skill.SettledSigma, Games: 300}}}
	seat := RatedSeat{Key: "open", Card: season.OpenCard, Mine: 2500, Theirs: 2500}
	play := func(outcome int) *RatingChange {
		t.Helper()
		ch := r.ApplyMatch(p, seat, outcome)
		if ch == nil || ch.Placement {
			t.Fatalf("not a placed competitive match: %+v", ch)
		}
		return ch
	}
	ch := play(0) // 2510 to under 2500: the first match under the floor
	if ch.After >= 2500 || ch.TierBefore != 3 || ch.TierAfter != 3 {
		t.Fatalf("first loss under the floor: %d, tier %d to %d", ch.After, ch.TierBefore, ch.TierAfter)
	}
	for i, outcome := range []int{0, 1, 0} { // matches 2 to 4 under the floor, one of them won
		ch = play(outcome)
		if ch.After >= 2500 || ch.TierAfter != 3 {
			t.Fatalf("match %d under the floor: SR %d, tier %d", i+2, ch.After, ch.TierAfter)
		}
	}
	if h := p.TierHold["open"]; h.Tier != 3 || h.Below != 4 {
		t.Fatalf("hold after four matches under: %+v", h)
	}
	ch = play(0) // the fifth, a loss: demoted
	if ch.TierBefore != 3 || ch.TierAfter != 2 || len(p.TierHold) != 0 {
		t.Fatalf("fifth loss under the floor: tier %d to %d, hold %v", ch.TierBefore, ch.TierAfter, p.TierHold)
	}
	if f := r.ratingFields(p, "open", 0); f["+0x22"] != 2 {
		t.Fatalf("the card shows tier %v after the demotion", f["+0x22"])
	}

	// four under then a win over the floor: the count starts again
	p.Ratings["open"], p.TierHold = 2505, nil
	for range 3 {
		play(0)
	}
	p.Ratings["open"] = 2490
	if ch = play(1); ch.After < 2500 || len(p.TierHold) != 0 || ch.TierAfter != 3 {
		t.Fatalf("a win back over the floor: SR %d, tier %d, hold %v", ch.After, ch.TierAfter, p.TierHold)
	}

	// Master: no protection
	p.Ratings["open"], p.TierHold = 3510, nil
	if ch = play(0); ch.After >= 3500 || ch.TierAfter != 4 {
		t.Fatalf("Master losing under 3500: SR %d, tier %d", ch.After, ch.TierAfter)
	}

	// an operator's rating far under a stale hold shows its own tier
	p.Ratings["open"], p.TierHold = 1800, map[string]accounts.TierHold{"open": {Tier: 3, Below: 1}}
	if got := ShownTier(p, "open", 1800); got != 1 {
		t.Fatalf("a stale hold two tiers up shows tier %d", got)
	}
}

// Competitive points stop at the 6000 the end page draws and never go down.
func TestCompetitivePointsStopAt6000(t *testing.T) {
	for _, c := range []struct{ balance, points, want int }{{100, 15, 115}, {5990, 15, 6000}, {6000, 15, 6000}, {6030, 15, 6030}} {
		if got := earn(c.balance, c.points); got != c.want {
			t.Errorf("%d + %d: %d, want %d", c.balance, c.points, got, c.want)
		}
	}
}

// 36301 +0x76 is set only for a placement at the cap.
func TestOnlyAPlacementAtTheCapClaimsTheHighestSR(t *testing.T) {
	for _, c := range []struct {
		ch   RatingChange
		want bool
	}{{RatingChange{Placed: true, After: 2236}, false}, {RatingChange{Placed: true, After: skill.PlacementCap}, true}, {RatingChange{After: 3950}, false}} {
		if got := MatchRating(&c.ch)["+0x78"].(Message)["+0x76"]; got != c.want {
			t.Errorf("placed %v at %d: +0x76 %v", c.ch.Placed, c.ch.After, got)
		}
	}
}

// A leave after placements counts as a loss for demotion protection.
func TestALeaveUnderTheFloorIsProtectedLikeALoss(t *testing.T) {
	r := newFixture(t).content.Ranked
	p := &accounts.Profile{RatedSeason: r.Current().Number, Ratings: map[string]int{"open": 2520}, Matches: map[string]int{"open": 40}}
	r.Lose(p, "open", 50)
	if p.Ratings["open"] != 2470 || ShownTier(p, "open", 2470) != 3 {
		t.Fatalf("first leave under the floor: SR %d, tier %d, hold %v", p.Ratings["open"], ShownTier(p, "open", 2470), p.TierHold)
	}
	for range 4 {
		r.Lose(p, "open", 1)
	}
	if sr := p.Ratings["open"]; ShownTier(p, "open", sr) != 2 || len(p.TierHold) != 0 {
		t.Fatalf("fifth leave under the floor: SR %d, tier %d, hold %v", sr, ShownTier(p, "open", sr), p.TierHold)
	}
}
