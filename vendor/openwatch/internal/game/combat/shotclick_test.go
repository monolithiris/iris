// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
)

// Catches: a click's shot leaving from the body between the states before and after its own command's step on a server that has run
// for days. The client keeps its states at float32 times (commands.KeptTime), so it finds the click among older ones. The first four
// are the shots of the clip of 2026-12-26: its second and third were hits on the client and misses here. The body moves 1 m a frame.
func TestAClickFindsTheStepsAsItsClientKeptThem(t *testing.T) {
	for _, c := range []struct {
		name       string
		frame, sub int
		want       float64 // in frames after the state before the command's own step
	}{
		{"the clip's first shot", 14782841, 85, -0.52},
		{"its second", 14782877, 126, -0.46},
		{"its third", 14782922, 77, -0.58},
		{"its fourth", 14782990, 192, 0.50},
		{"a server just started", 1000, 85, 0.31},
	} {
		kept := func(back int) (KeptStep, bool) {
			return KeptStep{Frame: c.frame - back, Feet: Vec{float64(1 - back), 0, 0}}, back < 64
		}
		at := float64(c.frame)*0.016 - commands.Command{Subframe: c.sub, HasClick: true}.ClickLead(16000)
		got, older, _, _ := feetAtClick(kept, at, 16000, 0.004)
		if older < 0 || math.Abs(got[0]-c.want) > 0.01 {
			t.Errorf("%s: the body stands at %.3f (step %d back), want %.2f", c.name, got[0], older, c.want)
		}
	}
}

// Catches: a blend across a teleport, a step the client never kept, and a click past either end of the steps kept.
func TestAClickAtTheEdgesOfTheStepsKept(t *testing.T) {
	steps := func(all ...KeptStep) func(int) (KeptStep, bool) { // newest first
		return func(back int) (KeptStep, bool) {
			if back >= len(all) {
				return KeptStep{}, false
			}
			return all[back], true
		}
	}
	at := func(frame float64) float64 { return frame * 0.016 }
	for _, c := range []struct {
		name string
		kept func(int) (KeptStep, bool)
		at   float64
		want float64
	}{
		{"between two", steps(KeptStep{101, 0, Vec{1}}, KeptStep{100, 0, Vec{0}}), at(100.5), 0.5},
		{"across a teleport", steps(KeptStep{101, 1, Vec{50}}, KeptStep{100, 0, Vec{0}}), at(100.5), 0},
		{"past the newest", steps(KeptStep{101, 0, Vec{1}}, KeptStep{100, 0, Vec{0}}), at(105), 1},
		{"before the oldest", steps(KeptStep{101, 0, Vec{1}}, KeptStep{100, 0, Vec{7}}), at(90), 7},
		// after 73 hours two frames can round to one time (17000001 to 17000000's): the client keeps the first alone
		{"a step never kept", steps(KeptStep{17000001, 0, Vec{9}}, KeptStep{17000000, 0, Vec{3}}), at(17000010), 3},
	} {
		if got, older, _, _ := feetAtClick(c.kept, c.at, 16000, 0.004); older < 0 || math.Abs(got[0]-c.want) > 0.001 {
			t.Errorf("%s: the body stands at %.3f (step %d back), want %.3f", c.name, got[0], older, c.want)
		}
	}
	if commands.KeptTime(17000001, 16000) != commands.KeptTime(17000000, 16000) {
		t.Error("the two frames of the last case keep different times: it checks nothing")
	}
	if _, older, _, _ := feetAtClick(steps(), 1, 16000, 0.004); older >= 0 {
		t.Error("a body with no step kept stands somewhere")
	}
}
