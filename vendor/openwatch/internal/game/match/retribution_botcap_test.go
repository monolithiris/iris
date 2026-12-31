// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// The admin bot cap counts the hero bots players requested. A mission with more living Talon units than the cap can still
// admit three ally bots.
func TestARetributionsUnitsLeaveRoomForThreeAllyBots(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	troopers := make([]uint64, gamehost.MaxBots+1)
	for i := range troopers {
		troopers[i] = guidname.HeroTrooper
	}
	a.runToFight(troopers...)
	units := livingUnits(a)
	if units <= gamehost.MaxBots {
		t.Fatalf("%d living mission units, want more than the %d ally bot cap", units, gamehost.MaxBots)
	}
	for i, hero := range archives.StoryHeroes[:3] {
		if _, err := a.m.SpawnBot(p, hero, gamehost.BotOptions{Team: gamehost.BotSelf, Place: &gamehost.BotPlace{Ahead: 2, Right: float64(i)}}); err != nil {
			t.Fatalf("ally bot %d of 3 with %d units out: %v", i+1, units, err)
		}
	}
}
