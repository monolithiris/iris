// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"path/filepath"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

// Only the queue cards whose 0C7 m_endorsementsEnabled is 0 offer no endorsements after their matches; every other card offers
// them, and so does a card the data does not know (a custom game).
func TestOnlyTheCardsRetailTurnsOffHaveNoEndorsements(t *testing.T) {
	t.Parallel()
	rules, err := LoadRules(filepath.Join(testutil.DataDir(t), "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	off := map[uint64]bool{}
	for _, low := range []uint64{0x1D, 0x30, 0x4B, 0x4C, 0x5B, 0x5E, 0x70, 0x71, 0x72, 0x87, 0xA9, 0xAE, 0x105, 0x108} {
		off[0x0630000000000000|low] = true
	}
	m := &Matchmaker{rules: rules}
	for card, r := range rules {
		if r.Endorsements == off[card] || m.Endorsements(card) == off[card] {
			t.Errorf("card %#x (%s) has endorsements %v, want %v", card, r.Name, r.Endorsements, !off[card])
		}
	}
	for card := range off {
		if _, ok := rules[card]; !ok {
			t.Errorf("card %#x is not in the data", card)
		}
	}
	if !m.Endorsements(0) || !m.Endorsements(guidname.CardQuickPlay) {
		t.Error("a custom game or Quick Play offers no endorsements")
	}
}
