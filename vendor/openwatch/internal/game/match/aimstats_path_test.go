// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/aimstat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// Each match of one id gets its own aim statistics file: a restart in place keeps the id, and the match it replaced wrote first.
// Catches: the new match writing over the old one's file.
func TestEachMatchOfOneIDGetsItsOwnAimStatsFile(t *testing.T) {
	dir := t.TempDir()
	for _, want := range []string{"m-aimstats.json", "m-aimstats-2.json", "m-aimstats-3.json"} {
		path := aimStatsPath(dir, "m")
		if filepath.Base(path) != want {
			t.Fatalf("path %s, want %s", filepath.Base(path), want)
		}
		if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Catches: a match whose aim statistics never reach the server's book, or reach it twice (a restart in place and then the last leave);
// a match in the Practice Range not marked as one, or another marked so.
func TestAnEndedMatchReportsItsAimOnce(t *testing.T) {
	for _, practice := range []bool{false, true} {
		endedMatchReports(t, practice)
	}
}

func endedMatchReports(t *testing.T, practice bool) {
	t.Helper()
	var got []aimstat.Summary
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) {
		d.AimReport = func(_ string, all []aimstat.Summary) { got = append(got, all...) }
	}, sceneHero{"Shooter", strikeHero, 0})
	for range 3 {
		s.order[0].TakeCommands([]commands.Command{{Frame: uint32(s.a.tick + 1), Yaw: 1000, Subframe: 128}})
		s.a.step()
	}
	s.a.m.maps.ModeGUID = guidname.ModeControl
	if practice {
		s.a.m.maps.ModeGUID = guidname.ModePracticeRange
	}
	s.a.m.Retire()
	s.a.m.Retire()
	if len(got) != 1 || got[0].Player != s.order[0].Name() || got[0].Frames == 0 || got[0].Range != practice {
		t.Errorf("the book got %+v", got)
	}
}

// Catches: the turns a sniper makes through the scope counted as turns no mouse makes.
func TestTurnsThroughAScopeAreNoMouseTurns(t *testing.T) {
	turns := func(buttons int) int {
		var got []aimstat.Summary
		s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) {
			d.AimReport = func(_ string, all []aimstat.Summary) { got = append(got, all...) }
		}, sceneHero{"Widow", guidname.HeroWidowmaker, 0})
		s.drive(0.6, actor{s.order[0], steady(input{held: true, buttons: buttons})}) // the scope comes up
		s.drive(1.6, actor{s.order[0], func(i int) input { return input{held: true, buttons: buttons, yaw: 10 * (i % 2)} }})
		s.a.m.Retire()
		if len(got) != 1 {
			t.Fatalf("%d reports", len(got))
		}
		return got[0].Turns
	}
	if open, scoped := turns(0), turns(btnSecondary); open < 90 || scoped > 1 {
		t.Errorf("%d turns counted without the scope and %d through it, want all and next to none", open, scoped)
	}
}
