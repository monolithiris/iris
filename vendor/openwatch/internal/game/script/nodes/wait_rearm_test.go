// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/runtime"
)

// endFrameOf runs frames from..to and gives the first frame after which the state is no longer on (-1: still on).
func endFrameOf(c *runtime.Component, s *runtime.State, from, to int) int {
	for f := from; f <= to; f++ {
		c.RunFrame(f, nil)
		if !s.Active {
			return f
		}
	}
	return -1
}

// A Wait with m_resetOnReentry begun again while on is slot 13: it drops the first timer of param 1
// and calls OnEnter again, so the timer is at the re-begin + the timeout, while the start time stays its first begin's
// and every other queued event of the state stays.
func TestARearmedWaitBegunAgainDropsOnlyItsTimer(t *testing.T) {
	node := stateNode(0, "STUStatescriptStateWait", `, "m_timeout": `+floatVar(0.1)+`, "m_resetOnReentry": 1`)
	c, inst := graphOf(t, 1, node)
	s := inst.State(0)
	s.Begin(0) // at 15 ms: its timer at 115
	start := s.Start
	c.RunFrame(1, nil)
	s.Begin(0) // at 31 ms: the timer at 131, in frame 8
	if s.Start != start {
		t.Errorf("the start time is %d after the re-begin, want %d (its first begin's)", s.Start, start)
	}
	if got := endFrameOf(c, s, 2, 20); got != 8 {
		t.Errorf("the re-armed wait ended after frame %d, want 8", got)
	}

	c, inst = graphOf(t, 1, node)
	s = inst.State(0)
	s.Begin(0)
	c.RunFrame(1, nil)
	s.Request(runtime.Abort, 0) // an abort and a begin in one drain: the abort is no timer, so it stays
	s.Begin(0)
	if got := endFrameOf(c, s, 2, 20); got != 2 {
		t.Errorf("the wait aborted and begun again ended after frame %d, want 2 (the abort's)", got)
	}
}

// A dynamic Wait (m_evaluateTimeoutDynamically) begun again keeps counting from its first begin: OnEnter puts it on the tick
// list and writes no start time, and the re-begin path leaves +0x48 as it was.
func TestARearmedDynamicWaitCountsFromItsFirstBegin(t *testing.T) {
	node := stateNode(0, "STUStatescriptStateWait", `, "m_timeout": `+floatVar(0.1)+`, "m_resetOnReentry": 1, "m_evaluateTimeoutDynamically": 1`)
	c, inst := graphOf(t, 1, node)
	s := inst.State(0)
	s.Begin(0) // at 15 ms: due at 115, in frame 7
	c.RunFrame(1, nil)
	s.Begin(0)
	if got := endFrameOf(c, s, 2, 20); got != 7 {
		t.Errorf("the re-begun dynamic wait ended after frame %d, want 7 (100 ms from its first begin)", got)
	}
}
