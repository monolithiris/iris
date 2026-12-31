// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/skill"
)

func TestQuickPlayResultKeepsPreviousCompetitiveSnapshot(t *testing.T) {
	t.Parallel()
	r := newFixture(t).content.Ranked
	p := accounts.New()
	p.RatedSeason = r.Current().Number - 1
	p.Ratings["tank"], p.Matches["tank"] = 3100, 40
	r.ApplyMatch(p, RatedSeat{Key: "qp:tank", Card: guidname.CardQuickPlay, Mine: 2300, Theirs: 2300}, 1)
	if p.RatedSeason != r.Current().Number-1 || p.Ratings["tank"] != 3100 || p.Matches["tank"] != 40 {
		t.Errorf("Quick Play changed competitive season %d, ratings %v, matches %v", p.RatedSeason, p.Ratings, p.Matches)
	}
	if p.Skill["qp:tank"].Games != 1 {
		t.Errorf("Quick Play did not record its hidden rating: %v", p.Skill)
	}
}

func TestNewSeasonRankPreviewDoesNotShowOldSR(t *testing.T) {
	t.Parallel()
	r := newFixture(t).content.Ranked
	p := accounts.New()
	current := r.Current()
	p.RatedSeason = current.Number - 1
	p.Ratings["tank"], p.Matches["tank"] = 3300, 30
	if rating, place, _, ranked := r.Rank(p, current.Card, guidname.IdentifierTank); !ranked || rating != 0 || place != 0 {
		t.Errorf("new-season rank preview = SR %d place %d ranked %v, want the new unrated placement", rating, place, ranked)
	}
	if p.RatedSeason != current.Number-1 || p.Ratings["tank"] != 3300 {
		t.Errorf("looking up the preview changed the saved rank: season %d and %v", p.RatedSeason, p.Ratings)
	}
}

// A new season resets SR, matches, placements and highs, and keeps a less sure hidden rating. An older profile keeps its
// ratings.
func TestANewSeasonWipesSRAndKeepsTheHiddenRating(t *testing.T) {
	r := newFixture(t).content.Ranked
	season := r.Current().Number
	old := &accounts.Profile{Ratings: map[string]int{"tank": 3100}, Matches: map[string]int{"tank": 40}}
	if !r.Roll(old) || old.RatedSeason != season || old.Ratings["tank"] != 3100 {
		t.Fatalf("a profile from before: season %d, tank %d", old.RatedSeason, old.Ratings["tank"])
	}
	p := &accounts.Profile{RatedSeason: season - 1, Ratings: map[string]int{"tank": 3100}, Matches: map[string]int{"tank": 40},
		Placements: map[string][]int{"tank": {1, 1, 2, 1, 1}}, SeasonHigh: map[string]int{"tank": 3200},
		Skill: map[string]skill.Rating{"tank": {Mu: 3150, Sigma: skill.SettledSigma, Games: 300}, "qp": {Mu: 2900, Sigma: skill.SettledSigma}}}
	if !r.Roll(p) {
		t.Fatal("the season did not roll")
	}
	if len(p.Ratings) != 0 || MatchesOf(p, "tank") != 0 || p.Placements != nil || p.SeasonHigh != nil || !r.Placing(p, "tank") {
		t.Fatalf("after the roll: ratings %v, matches %v, placements %v", p.Ratings, p.Matches, p.Placements)
	}
	if p.Skill["tank"].Mu != 3150 || p.Skill["tank"].Sigma != skill.SeasonSigma || p.Skill["qp"].Sigma != skill.SettledSigma {
		t.Fatalf("hidden ratings after the roll: %+v", p.Skill)
	}
	if r.Roll(p) {
		t.Fatal("the season rolled twice")
	}
}

func TestTheSeasonViewDoesNotChangeTheProfile(t *testing.T) {
	r := newFixture(t).content.Ranked
	season := r.Current().Number
	old := &accounts.Profile{RatedSeason: season - 1, Ratings: map[string]int{"open": 2600}, Skill: map[string]skill.Rating{"open": {Mu: 2700, Sigma: 100}}}
	view := r.SeasonView(old)
	if view.Ratings["open"] != 0 || view.RatedSeason != season {
		t.Fatalf("view: SR %d, season %d", view.Ratings["open"], view.RatedSeason)
	}
	if old.Ratings["open"] != 2600 || old.RatedSeason != season-1 || old.Skill["open"].Sigma != 100 {
		t.Fatalf("profile changed: SR %d, season %d, sigma %v", old.Ratings["open"], old.RatedSeason, old.Skill["open"].Sigma)
	}
	fresh := &accounts.Profile{}
	if r.SeasonView(fresh) != fresh || fresh.RatedSeason != 0 {
		t.Fatalf("a fresh profile changed: season %d", fresh.RatedSeason)
	}
}
