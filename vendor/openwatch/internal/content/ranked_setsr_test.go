// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"testing"

	"openwatch/internal/accounts"
)

// Catches: an operator's SR that the next match pulls back towards the hidden rating, or that leaves the player in
// placements. A set SR shows at once, ends placements, and a lost match moves it from there.
func TestAnOperatorsSRHoldsThroughTheNextMatch(t *testing.T) {
	r := newFixture(t).content.Ranked
	p := &accounts.Profile{}
	if !r.Placing(p, "damage") {
		t.Fatal("a new account is not in placements")
	}
	r.SetSR(p, "damage", 3500)
	if got := RatingOf(p, "damage"); got != 3500 {
		t.Fatalf("SR %d, want 3500", got)
	}
	if r.Placing(p, "damage") {
		t.Fatal("still in placements after the SR was set")
	}
	if mu := MMR(p, "damage").Mu; mu != 3500 {
		t.Fatalf("hidden rating %v, want 3500", mu)
	}
	if _, ok := p.Ratings["tank"]; ok {
		t.Fatal("setting damage set tank too")
	}
	r.Lose(p, "damage", 25)
	if got := RatingOf(p, "damage"); got < 3450 || got >= 3500 {
		t.Fatalf("SR %d after a lost match, want a little under 3500", got)
	}
	r.SetSR(p, "tank", 9000)
	if got := RatingOf(p, "tank"); got != MaxRating {
		t.Fatalf("SR %d, want the cap %d", got, MaxRating)
	}
}
