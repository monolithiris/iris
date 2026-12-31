// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package archives

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
)

func TestStormRisingStoryCardsUseTheirOwnResources(t *testing.T) {
	const mode = 0x0230000000000043
	host, hosted := HostOf(mode)
	if !hosted {
		t.Fatal("Storm Rising is not hosted")
	}
	for i, card := range []uint64{guidname.CardStormRisingStoryNormal, guidname.CardStormRisingStoryHard, guidname.CardStormRisingStoryExpert, guidname.CardStormRisingStoryLegendary} {
		mission, ok := Of(mode, card)
		if !ok || mission.Difficulty != i+1 || mission.AllHeroes || mission.Ruleset != guidname.RulesetStormRisingStory || !mission.Has(RuleStory) {
			t.Fatalf("story card %X: %+v, known %v", card, mission, ok)
		}
		if !slices.Equal(host.Heroes, []uint64{0x02E0000000000004, 0x02E0000000000029, 0x02E0000000000003, 0x02E0000000000009}) {
			t.Fatalf("wrong serialized story roster: %X", host.Heroes)
		}
		for hero, theme := range map[uint64]uint64{
			0x02E0000000000004: 0x0A500000000015DB,
			0x02E0000000000029: 0x0A500000000016D7,
			0x02E0000000000003: 0x0A5000000000170F,
			0x02E0000000000009: 0x0A500000000016D3,
		} {
			if got, ok := host.Skin(mission, hero); !ok || got != theme {
				t.Fatalf("hero %X theme %X, known %v; want %X", hero, got, ok, theme)
			}
		}
	}
}
