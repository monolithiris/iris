// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package archives

import "testing"

func TestUprisingStoryCardsSelectTheirDifficulty(t *testing.T) {
	for rank, card := range []uint64{0x0630000000000029, 0x0630000000000024, 0x063000000000002A, 0x063000000000002B} {
		mission, ok := Of(0x023000000000000F, card)
		if !ok || mission.Difficulty != rank+Normal || mission.AllHeroes || mission.Ruleset != 0x0FD0000000000061 {
			t.Errorf("card %X: mission %+v, recognized %v", card, mission, ok)
		}
	}
}
