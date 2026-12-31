// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import (
	"testing"

	"openwatch/internal/testutil"
)

// The achievements file holds the 154 achievements a retail 1.74 capture lists in 28001 +0x90 (0E6 GUIDs), every reward is
// an unlock of the item table, the kinds count as the install has them, and the derived sums name the stat they add up.
func TestAchievementsAreTheGameData(t *testing.T) {
	dir := testutil.DataDir(t)
	a, err := LoadAchievements(dir)
	if err != nil {
		t.Fatal(err)
	}
	items, err := LoadItems(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.List) != 154 {
		t.Fatalf("%d achievements, want 154", len(a.List))
	}
	kinds := map[string]int{}
	for _, e := range a.List {
		kinds[e.Kind]++
		if e.ID>>48 != 0x0E60 {
			t.Errorf("id %016X is not an 0E6 GUID", e.ID)
		}
		if e.Reward != 0 && items.Get(e.Reward) == nil {
			t.Errorf("%016X: reward %016X is no unlock of the item table", e.ID, e.Reward)
		}
	}
	want := map[string]int{AchieveStatescript: 130, AchieveDistinct: 10, AchieveStat: 9, AchieveLevel: 3, AchieveHeroUnlocks: 1, AchieveFriend: 1}
	for k, n := range want {
		if kinds[k] != n {
			t.Errorf("%d of kind %s, want %d", kinds[k], k, n)
		}
	}
	reaper := a.Get(0x0E60000000000002) // the Death Blossom one
	if reaper == nil || reaper.Criterion != 0x0D80000000001B63 || reaper.Reward != 0x0250000000000760 {
		t.Fatalf("0x...002: %+v", reaper)
	}
	if got := a.ForCriterion(0x0D80000000001B63); len(got) != 1 || got[0] != reaper || !a.IsCriterion(0x0D80000000001B63) {
		t.Errorf("its criterion finds %v", got)
	}
	// 100 wins: Games Won 0x...099, the all-maps sum of Map Wins 0x...08D (MEASURED, tools/statdump).
	if wins := a.Get(0x0E60000000000156); wins == nil || wins.Stat != 0x0860000000000099 || wins.Of != 0x086000000000008D ||
		wins.Amount != 100 || !wins.Career || !AnyOwner(wins.Owner) {
		t.Errorf("100 wins: %+v", wins)
	}
	if medals := a.Get(0x0E60000000000160); medals == nil || medals.Of != 0x0860000000000373 || !medals.Career {
		t.Errorf("50 medals: %+v", medals)
	}
	if bombs := a.Get(0x0E6000000000016C); bombs == nil || bombs.Career || AnyOwner(bombs.Owner) || bombs.Amount != 4 || bombs.Of != 0 {
		t.Errorf("four Pulse Bombs: %+v", bombs)
	}
	// "in Quick or Competitive Play" in the description: 66 statescript, the 9 stat ones, a win on 12 maps and the game with a
	// friend. A mode's own (Junkenstein's Revenge on Hard) and the level count in every mode.
	scoped := 0
	for _, e := range a.List {
		if len(e.Modes) > 0 {
			scoped++
		}
	}
	if scoped != 77 || !reaper.CountsIn(ModeQuickPlay) || !reaper.CountsIn(ModeCompetitive) || reaper.CountsIn(ModeArcade) ||
		reaper.CountsIn(ModeVersusAI) || reaper.CountsIn("") {
		t.Errorf("%d limited to Quick or Competitive Play, Reaper's %v", scoped, reaper.Modes)
	}
	if hard, level := a.Get(0x0E60000000000197), a.Get(0x0E60000000000157); !hard.CountsIn(ModeArcade) || !level.CountsIn("") {
		t.Errorf("Junkenstein on Hard %v, level 10 %v", hard.Modes, level.Modes)
	}
	var none *Achievements
	if none.IsCriterion(1) {
		t.Error("a nil table met a criterion")
	}
}
