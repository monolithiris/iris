// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// seenMissScene is Echo pressing Duplicate with an enemy Ashe 10 m ahead. With moved, Ashe stood 60 m ahead (past the search's
// 40 m) until a tick before the press, and Echo's commands name a view delay of 0.3 s, so her rewound view still has Ashe out of
// reach: the search as seen finds nobody, the search now finds Ashe.
func seenMissScene(t *testing.T, moved bool) (*Player, bool) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroNamed(t, "Echo"), 0}, sceneHero{"Bravo", heroNamed(t, "Ashe"), 1})
	s.acked = map[*Player]int{}
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	if moved {
		s.placeFrom(e, a, [3]float64{0, 0, 60})
	} else {
		s.placeFrom(e, a, [3]float64{0, 0, 10})
	}
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(1, actor{a, steady(input{})}, actor{e, steady(input{})})
	if moved { // straight onto the axis
		at := a.mover.Position
		e.mover.Relocate([3]float64{at[0], at[1], at[2] + 10})
		s.a.run(0.02) // the history takes the new place; the rewind 0.3 s back does not
	}
	for i := 0; i < 60; i++ {
		in := input{}
		if moved {
			in.delay = 300 // the client drew the others 0.3 s back
		}
		if i == 0 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
	}
	return a, a.held.control != 0 || a.driven() != nil || a.pending != nil
}

// Catches: no server line when a player's own search misses only because of the rewind to where his client drew the others (the
// s32 diagnostic, Match.noteSeenMiss), and a line on a search that found its target as seen.
func TestSeenMissIsLoggedOnlyWhenTheRewindAloneMisses(t *testing.T) {
	t.Parallel()
	if a, started := seenMissScene(t, true); a.seenMissAt == 0 {
		t.Errorf("Echo's Duplicate missed Ashe only in the rewound view and no seen-miss line went out (started %v, frame %d, tick %d)", started, a.lastCommand.Frame, a.m.tick)
	}
	if a, started := seenMissScene(t, false); a.seenMissAt != 0 {
		t.Errorf("a seen-miss line went out for a Duplicate with Ashe ahead all along (started %v)", started)
	}
}
