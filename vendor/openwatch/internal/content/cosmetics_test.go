// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content_test

import (
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/content"
	"openwatch/internal/testutil"
)

// Catches: a player handed to a match with no cosmetics wears nothing, so every emote slot of component 65 is empty, the
// wheel's emote test (0x5AD n107, STUConfigVarEquippedEmote != null) fails and no emote script 0x69A begins. A new account wears its
// heroes' starting loadouts (the collection's worn entries): every hero has an emote in the ring's first slot.
func TestANewAccountWearsAnEmoteOnEveryHero(t *testing.T) {
	t.Parallel()
	data := testutil.DataDir(t)
	lists, err := catalog.LoadCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(lists.Heroes) == 0 {
		t.Skip("no lobby collection data")
	}
	items, err := catalog.LoadItems(data)
	if err != nil {
		t.Fatal(err)
	}
	c, err := content.NewCollection(lists, items)
	if err != nil {
		t.Fatal(err)
	}
	worn := c.Cosmetics(&accounts.Profile{})
	if len(worn) < 3 {
		t.Fatalf("%d heroes wear anything, want every hero (%d)", len(worn), len(c.Heroes))
	}
	for _, hero := range c.Heroes {
		if w := worn[hero]; len(w.Emotes) == 0 || w.Emotes[0] == 0 {
			t.Errorf("hero %#x wears no emote in the first slot: %+v", hero, w)
		}
	}
}
