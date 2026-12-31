// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"encoding/json"
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
)

// The healer's saved settings as a client saved them (22200, block +0x78): a hero control (0x98B7) and two of the
// communication wheel's slots, read as the profile reads its numbers. The match gets them by hero and variable.
func TestTheHeroSettingsAreReadFromTheSavedSettingsBlock(t *testing.T) {
	text := `{"+0x78": {"+0x0": [
		{"+0x0": 207165582859042820, "+0x8": 972777519512066231, "+0x10": 1},
		{"+0x0": 207165582859042820, "+0x8": 972777519512056559, "+0x10": 761108337025614194},
		{"+0x0": 207165582859042820, "+0x8": 972777519512056560, "+0x10": 761108337025614187}]}}`
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var settings map[string]any
	if err := dec.Decode(&settings); err != nil {
		t.Fatal(err)
	}
	got := heroSettingsOf(settings)
	const healer = guidname.HeroMercy
	if got[healer][0x98B7] != 1 || got[healer][0x72EF] != guidname.SlotEmoteUp || len(got) != 1 {
		t.Fatalf("read %v, want the healer's 0x98B7 = 1 and her wheel's slots", got)
	}
	if heroSettingsOf(nil) == nil || len(heroSettingsOf(nil)) != 0 {
		t.Fatal("a profile with no settings gives no hero settings")
	}
}
