// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import "openwatch/internal/game/guidname"

const (
	yetiPreferHunter = guidname.TypeCard | 0x4B
	yetiPreferYeti   = guidname.TypeCard | 0x5B
)

// queuePool is the parent card for the two Yeti Hunter preferences. The ticket keeps its selected card.
func queuePool(card uint64) uint64 {
	if card == yetiPreferYeti {
		return yetiPreferHunter
	}
	return card
}

func yetiPreferredTeam(card uint64) int {
	switch card {
	case yetiPreferYeti:
		return 0
	case yetiPreferHunter:
		return 1
	default:
		return -1
	}
}

func shareYetiQueueSettings(saved map[uint64]savedMode) {
	old, ok := saved[yetiPreferYeti]
	if !ok {
		return
	}
	shared := saved[yetiPreferHunter]
	if shared.PlayersToStart == 0 {
		shared.PlayersToStart = old.PlayersToStart
	}
	if shared.FillRunning == nil {
		shared.FillRunning = old.FillRunning
	}
	if shared.FillBots == nil {
		shared.FillBots = old.FillBots
	}
	if shared.Pairs == nil {
		shared.Pairs = old.Pairs
	}
	saved[yetiPreferHunter] = shared
	delete(saved, yetiPreferYeti)
}
