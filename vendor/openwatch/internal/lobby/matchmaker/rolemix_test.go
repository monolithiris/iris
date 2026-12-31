// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"path/filepath"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

// Catches: a fill that takes a role mix of its own for a card that lists none (the Play vs AI cards), a role-queue card whose own
// slots are replaced by another card's, and a team size no card has slots for given a mix. Over the install's cards: a 6v6 card
// with slots gives them; the Play vs AI cards (no slots) take the mix most of the cards of six give, two tanks, two damage and two
// support (22 of the 24 cards with slots add up to six: 22 give 2/2/2, one 3/1/2, one 0/0/0 which has no total); a size no card
// adds up to has no mix.
func TestTheRoleMixOfAFillIsTheCardsOwnOrTheMostCommonOfItsSize(t *testing.T) {
	t.Parallel()
	rules, err := LoadRules(filepath.Join(testutil.DataDir(t), "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	equal := func(a, b map[string]int) bool {
		if len(a) != len(b) {
			return false
		}
		for k, v := range a {
			if b[k] != v {
				return false
			}
		}
		return true
	}
	for _, card := range []uint64{guidname.CardPlayVsAIAILevel1, guidname.CardPlayVsAIAILevel2, guidname.CardPlayVsAIAILevel3} {
		if got := RoleMix(rules, card, 6); !equal(got, want) {
			t.Errorf("card %#x: mix %v, want %v", card, got, want)
		}
	}
	own := 0
	for card, r := range rules {
		if roleTotal(r.Roles) == 6 {
			own++
			if got := RoleMix(rules, card, 6); !equal(got, roleNames(r.Roles)) {
				t.Errorf("card %#x (%s) has slots %v and gets %v", card, r.Name, r.Roles, got)
			}
		}
	}
	if own < 20 {
		t.Errorf("only %d cards of the data have slots adding up to six", own)
	}
	if got := RoleMix(rules, guidname.CardPlayVsAIAILevel1, 97); len(got) != 0 {
		t.Errorf("a team of 97 has the mix %v", got)
	}
}
