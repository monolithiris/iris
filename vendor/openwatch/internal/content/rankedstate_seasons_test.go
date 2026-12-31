// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/jamcodec"
)

// Catches: a competitive state (36300) whose season list (+0x98) misses the season's competitive cards. The loading
// screen checks whether the match lobby's card (53000 +0x78 +0x0 +0x0) appears in this list by entry +0x18, so both
// role queue and open queue cards for the current season must be present.
func TestTheCompetitiveStateListsTheSeasonsCards(t *testing.T) {
	f := newFixture(t)
	r := f.content.Ranked
	season := r.Current()
	state := r.State(&accounts.Profile{}, true)
	listed := map[uint64]bool{}
	for _, e := range jamcodec.ListAt(state, "+0x98") {
		m, _ := e.(Message)
		listed[jamcodec.UintAt(m, "+0x18")] = true
	}
	for _, card := range []uint64{season.Card, season.OpenCard} {
		if card != 0 && !listed[card] {
			t.Errorf("season %d: card %#x not in the season list (%d entries)", season.Number, card, len(listed))
		}
	}
	if season.Card == 0 {
		t.Fatal("the current season has no card")
	}
}
