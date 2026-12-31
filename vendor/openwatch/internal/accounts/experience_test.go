// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package accounts

import "testing"

func TestAMatchPaysCompletionWinTimeAndTheDaysFirstWin(t *testing.T) {
	p := &Profile{Level: 5}
	if gain, first := p.MatchXP(Win, 300, 20000); gain != 250+500+1203+1500 || !first {
		t.Fatalf("win of 300 s: %d first %v, want 3453 true", gain, first)
	}
	p.FirstWinDay = 20000
	if gain, first := p.MatchXP(Win, 300, 20000); gain != 1953 || first {
		t.Fatalf("second win of the day: %d first %v, want 1953 false", gain, first)
	}
	if gain, _ := p.MatchXP(Loss, 300, 20001); gain != 1453 {
		t.Fatalf("loss: %d, want 1453", gain)
	}
}

func TestAGainThatCrossesALevelRaisesItAndGivesABox(t *testing.T) {
	p := &Profile{Level: 1, Experience: 1000}
	rows, boxes := p.AddExperience(2700)
	want := []LevelRow{{1500, 500, 1000, 1}, {3000, 2200, 0, 2}}
	if len(rows) != 2 || rows[0] != want[0] || rows[1] != want[1] || boxes != 1 || p.Level != 2 || p.Experience != 2200 {
		t.Fatalf("rows %v boxes %d level %d xp %d", rows, boxes, p.Level, p.Experience)
	}
	rows, boxes = p.AddExperience(800)
	if len(rows) != 2 || rows[1] != (LevelRow{4500, 0, 0, 3}) || boxes != 1 || p.Experience != 0 {
		t.Fatalf("exact boundary: rows %v boxes %d xp %d", rows, boxes, p.Experience)
	}
	p = &Profile{Level: 100, Experience: 19000}
	if rows, boxes = p.AddExperience(500); len(rows) != 1 || boxes != 0 || p.Experience != 19500 || rows[0].Cost != 20000 {
		t.Fatalf("level 100: rows %v boxes %d xp %d", rows, boxes, p.Experience)
	}
}

// Levels from 100 onward always cost 20,000 XP and do not reset across 100-level promotions.
func TestLevelsAfterAHundredCostTwentyThousandAcrossPromotions(t *testing.T) {
	for _, level := range []int{100, 101, 150, 199, 200, 201, 999, 2500} {
		if c := LevelCost(level); c != 20000 {
			t.Errorf("level %d costs %d, want 20000", level, c)
		}
	}
	p := &Profile{Level: 199, Experience: 19000}
	rows, boxes := p.AddExperience(22000)
	if p.Level != 201 || p.Experience != 1000 || boxes != 2 || len(rows) != 3 || rows[1].Cost != 20000 {
		t.Errorf("199 + 22000 over a promotion: level %d xp %d boxes %d rows %v", p.Level, p.Experience, boxes, rows)
	}
}

func TestModifiersPayTheGroupBonusTheLeaverPenaltyAndTheCustomDailyLimit(t *testing.T) {
	p := &Profile{}
	if g, n := p.ApplyModifiers(1000, Modifiers{Grouped: true}, 20000); g != 1200 || !n.Group || n.CustomLimit {
		t.Fatalf("grouped: %d %+v, want 1200 with the group notice", g, n)
	}
	if g, n := p.ApplyModifiers(1000, Modifiers{ChronicLeaver: true}, 20000); g != 250 || n.Group {
		t.Fatalf("leaver: %d %+v, want 250", g, n)
	}
	if g, n := p.ApplyModifiers(1000, Modifiers{Grouped: true, ChronicLeaver: true}, 20000); g != 300 || !n.Group {
		t.Fatalf("both: %d %+v, want 300", g, n)
	}
	if g, n := p.ApplyModifiers(XPCustomDailyLimit-100, Modifiers{CustomGame: true}, 20000); g != XPCustomDailyLimit-100 || n.CustomLimit {
		t.Fatalf("custom under the limit: %d %+v", g, n)
	}
	if g, n := p.ApplyModifiers(1000, Modifiers{CustomGame: true}, 20000); g != 100 || !n.CustomLimit {
		t.Fatalf("custom over the limit: %d %+v, want 100 and the limit notice", g, n)
	}
	if g, n := p.ApplyModifiers(1000, Modifiers{CustomGame: true}, 20001); g != 1000 || n.CustomLimit {
		t.Fatalf("custom next day: %d %+v, want 1000", g, n)
	}
}

func TestTheLeaveHistoryMakesAChronicLeaverAtThePenaltyRate(t *testing.T) {
	p := &Profile{}
	for range 5 {
		p.RecordMatch(true)
	}
	for range 14 {
		p.RecordMatch(false)
	}
	if p.ChronicLeaver() || p.LeaveRate() != 0.25 {
		t.Fatalf("5 of 20 left: rate %v chronic %v, want 0.25 and no penalty", p.LeaveRate(), p.ChronicLeaver())
	}
	p.RecordMatch(true) // the window's 20th match
	if !p.ChronicLeaver() || p.LeaveRate() != 0.3 {
		t.Fatalf("6 of 20 left: rate %v chronic %v, want 0.3 and the penalty", p.LeaveRate(), p.ChronicLeaver())
	}
	for range LeaverWindow {
		p.RecordMatch(false)
	}
	if p.LeftGames != 0 || p.ChronicLeaver() {
		t.Fatalf("after %d completed matches: %#x, want the left ones out of the window", LeaverWindow, p.LeftGames)
	}
}
