// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
)

// swapHost answers that every master is the player, who plays hero.
type swapHost struct {
	Host
	hero uint64
}

func (h *swapHost) Master(uint32) (uint32, uint64, bool) { return 0xA0000100, h.hero, true }

// Catches: the swap rule (entities.Set.swapped) ending the pets of the body a player controls (issue 243), and a fix that
// keeps any pet while a copy is driven. Echo (hero 1) drives her Duplicate copy of Zarya (hero 2): the copy's pets are
// Zarya's and stand while she controls the copy; they go when the controls come back. Her own pets stand through the
// Duplicate, a pet of a third hero goes during it, and a real swap (to hero 3) still ends hers. Orisa's barrier 0x14A1
// stands in for every pet: any pet definition does, the rule reads only the pet, its master and its hero.
func TestThePetsOfABodyItsMasterControlsAreNoSwap(t *testing.T) {
	t.Parallel()
	record, ok := gamedatatest.Graphs(t).Definition(guidname.EntityOrisaBarrier)
	if !ok || !IsPet(record) {
		t.Fatal("no pet definition 14A1 in the data")
	}
	const player, copyBody uint32 = 0xA0000100, 0xA0040004
	controlled := true
	host := &swapHost{hero: 1}
	s := &Set{
		cfg: Config{Host: host, Controllers: func(entity uint32) (uint32, bool) {
			if entity == copyBody && controlled {
				return player, true
			}
			return 0, false
		}},
		list: []*Entity{{ID: copyBody, Body: true, Master: player, Hero: 2}},
	}
	copied := &Entity{ID: 9, Record: record, Master: player, Hero: 2}
	own := &Entity{ID: 10, Record: record, Master: player, Hero: 1}
	third := &Entity{ID: 11, Record: record, Master: player, Hero: 3}
	for _, c := range []struct {
		what       string
		controlled bool
		hero       uint64
		copied     bool
		own        bool
		third      bool
	}{
		{"during the Duplicate", true, 1, false, false, true},
		{"after the Duplicate", false, 1, true, false, true},
		{"after a real swap", false, 3, true, true, false},
	} {
		controlled, host.hero = c.controlled, c.hero
		if got := s.swapped(copied); got != c.copied {
			t.Errorf("%s: the copy's pet swapped %v, want %v", c.what, got, c.copied)
		}
		if got := s.swapped(own); got != c.own {
			t.Errorf("%s: her own pet swapped %v, want %v", c.what, got, c.own)
		}
		if got := s.swapped(third); got != c.third {
			t.Errorf("%s: a pet of a third hero swapped %v, want %v", c.what, got, c.third)
		}
	}
}
