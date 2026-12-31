// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Catches: a target selector's score not running from its near value to its far one and holding at the ends (0xD7C n10: 8 at 4 m,
// 0.01 at 40 m), so that a unit does not prefer the foe in front of it.
func TestASelectorsRampHoldsAtItsEnds(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ at, want float64 }{{0, 8}, {4, 8}, {22, 4.005}, {40, 0.01}, {100, 0.01}} {
		if got := ramp(c.at, 4, 40, 8, 0.01); got < c.want-1e-9 || got > c.want+1e-9 {
			t.Errorf("at %v m the score is %v, want %v", c.at, got, c.want)
		}
	}
}

// Catches: TargetSelectorSeenTime read by nothing (0x0C5B n46: m_maxScore 5, 2 s to it, 1 s from it to none), so a controller
// did not favour the foe it has had longest in sight. Seen 1 s: half the score; seen 3 s: all of it; unseen 0.5 s: half.
func TestASeenTimeSelectorScoresTheTimeInSight(t *testing.T) {
	t.Parallel()
	fields := map[string]expr.Value{"m_maxScore": 5.0, "m_timeForMaxScore": 2.0, "m_timeFromMaxScoreToNoScore": 1.0}
	s := TargetSelection{[]nodes.AIState{{Class: selectSeenTime, Read: func(field string, _ int, _ expr.Value) expr.Value { return fields[field] }}}}
	for _, c := range []struct {
		visible      bool
		seen, unseen float64
		want         float64
	}{{true, 1, 0, 2.5}, {true, 3, 0, 5}, {false, 0, 0.5, 2.5}, {false, 0, 2, 0}} {
		if got, _ := s.Rate(1, Candidate{Entity: 2, Visible: c.visible, VisibleFor: c.seen, UnseenFor: c.unseen}, nil); got != c.want {
			t.Errorf("seen %v for %v s, unseen %v s: %v, want %v", c.visible, c.seen, c.unseen, got, c.want)
		}
	}
}
