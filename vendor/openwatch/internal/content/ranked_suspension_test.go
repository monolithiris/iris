// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
)

// suspensionShown is the seconds left (+0x20) of every competitive card of 36300, which must agree.
func suspensionShown(t *testing.T, r *Ranked, p *accounts.Profile) float64 {
	t.Helper()
	cards := jamcodec.ListAt(jamcodec.MessageAt(r.State(p, true), "+0x80"), "+0x0")
	if len(cards) < 2 {
		t.Fatalf("%d competitive cards", len(cards))
	}
	first := cards[0].(Message)["+0x20"].(float64)
	for _, c := range cards[1:] {
		if left := c.(Message)["+0x20"].(float64); left != first {
			t.Fatalf("the cards show %v and %v seconds", first, left)
		}
	}
	return first
}

// A competitive suspension shows on every card as its seconds left, which the client counts down; a ban for the season and
// none as 0.
func TestTheCardsShowACompetitiveSuspensionsTimeLeft(t *testing.T) {
	r := newFixture(t).content.Ranked
	if left := suspensionShown(t, r, &accounts.Profile{}); left != 0 {
		t.Fatalf("no suspension shows %v seconds", left)
	}
	if left := suspensionShown(t, r, &accounts.Profile{CompSuspended: int64(now) + 3600}); left != 3600 {
		t.Fatalf("a suspension of an hour shows %v seconds", left)
	}
	if left := suspensionShown(t, r, &accounts.Profile{CompSuspended: int64(now) - 1}); left != 0 {
		t.Fatalf("a suspension that is over shows %v seconds", left)
	}
	if left := suspensionShown(t, r, &accounts.Profile{CompBanSeason: r.Current().Number}); left != 0 {
		t.Fatalf("a ban for the season shows %v seconds: it locks the cards instead (SlotCompBan)", left)
	}
}

// A placed player's leave costs the rating loss, never below 1.
func TestALossTakesTheRatingDown(t *testing.T) {
	r := newFixture(t).content.Ranked
	p := accounts.Default()
	p.Ratings["tank"], p.Matches["tank"] = 2333, 10
	r.Lose(p, "tank", 50)
	if RatingOf(p, "tank") != 2283 || MatchesOf(p, "tank") != 11 || WinsOf(p, "tank") != 0 {
		t.Fatalf("rating %d, matches %d, wins %d", RatingOf(p, "tank"), MatchesOf(p, "tank"), WinsOf(p, "tank"))
	}
	p.Ratings["open"], p.Matches["open"] = 20, 30
	r.Lose(p, "open", 50)
	if RatingOf(p, "open") != 1 {
		t.Fatalf("rating %d, want 1", RatingOf(p, "open"))
	}
}

// A leave during placements is a lost placement; leaving the last one places the player.
func TestALeaveDuringPlacementsIsALostPlacement(t *testing.T) {
	r := newFixture(t).content.Ranked
	p := accounts.Default()
	need := r.PlacementsOf("tank")
	for i := range need {
		if !r.Placing(p, "tank") {
			t.Fatalf("placed after %d of %d placements", i, need)
		}
		r.Lose(p, "tank", 50)
	}
	if r.Placing(p, "tank") || len(p.Placements["tank"]) != need || p.Placements["tank"][0] != PlacementLoss {
		t.Fatalf("after %d leaves: placing %v, results %v", need, r.Placing(p, "tank"), p.Placements["tank"])
	}
	if got := RatingOf(p, "tank"); got >= 2350 || got < 1500 {
		t.Fatalf("%d lost placements placed the player at %d", need, got)
	}
}
