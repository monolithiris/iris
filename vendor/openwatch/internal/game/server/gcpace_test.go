// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"testing"
	"time"

	"openwatch/internal/gamehost"
)

func TestACollectionStartsBetweenTheTicksOnlyWhenDueAndWithRoomBeforeEveryTick(t *testing.T) {
	for _, c := range []struct {
		live, goal, heap uint64
		due              bool
	}{
		{100, 500, 339, false}, // short of 0.6 of the way
		{100, 500, 340, true},
		{100, 500, 371, true},
		{100, 500, 372, false}, // 0.68 of the way: the runtime's own collection may run already
		{100, 500, 600, false}, // past the goal: the runtime's own collection runs
		{100, 100, 900, false}, // no way to go: a goal the memory limit pins
		{0, 4 << 20, 2600 << 10, true},
	} {
		if got := gcDue(c.live, c.goal, c.heap); got != c.due {
			t.Errorf("gcDue(%d, %d, %d) = %v, want %v", c.live, c.goal, c.heap, got, c.due)
		}
	}

	s := New(Config{})
	a, b := &runner{server: s}, &runner{server: s}
	s.runners = []*runner{a, b}
	now := time.Now()
	if !s.roomForGC(now) {
		t.Error("no runner works or has said its next tick, yet there is no room")
	}
	b.workBegan.Store(now.UnixNano())
	if s.roomForGC(now) {
		t.Error("a runner is in its tick, yet there is room")
	}
	b.endWork()
	a.nextDue.Store(now.Add(gcRoom + time.Millisecond).UnixNano())
	b.nextDue.Store(now.Add(10 * time.Millisecond).UnixNano())
	if !s.roomForGC(now) {
		t.Error("every next tick is past gcRoom, yet there is no room")
	}
	b.nextDue.Store(now.Add(gcRoom - time.Millisecond).UnixNano()) // another match's tick, 1 ms short of gcRoom
	if s.roomForGC(now) {
		t.Error("a runner's tick is due within gcRoom, yet there is room")
	}

	p := newGCPacer()
	p.due = func() bool { return true }
	called := false
	p.running.Store(true) // a collection started between the ticks still runs: no second one, no look at the runners
	p.between(func() bool { called = true; return true })
	if called {
		t.Error("a second collection was looked at while the first runs")
	}
	p.running.Store(false)
	p.between(func() bool { called = true; return true })
	if !called || !p.running.Load() {
		t.Errorf("a due collection with room: looked at the runners %v, started %v", called, p.running.Load())
	}
	for p.running.Load() {
		time.Sleep(time.Millisecond)
	}
}

// Catches: no collection by the clock when one is due, a second behind it, or the runtime's own period not given back.
func TestACollectionByTheClockIsAskedForOnceAndThePeriodGivenBack(t *testing.T) {
	const own = int64(2 * time.Minute)
	period := own
	defer func(old *int64) { gcPeriod = old }(gcPeriod)
	gcPeriod = &period
	p := newGCPacer()
	heap, cycles := uint64(100), uint64(7)
	p.look = func() (uint64, uint64, uint64, uint64) { return 100, 500, heap, cycles }
	began := time.Now()
	for _, c := range []struct {
		what         string
		after        time.Duration
		heap, cycles uint64
		room         bool
		want         int64
	}{
		{"a collection just ended", 0, 100, 7, true, own},
		{"short of 0.6 of the way", 10 * time.Second, 339, 7, true, own},
		{"due, but a tick is near", 20 * time.Second, 341, 7, false, own},
		{"due, with room", 21 * time.Second, 342, 7, true, int64(21 * time.Second)},
		{"asked for already", 22 * time.Second, 370, 7, true, int64(21 * time.Second)},
		{"it ended", 23 * time.Second, 110, 8, true, own},
		{"0.64 of the way with no room", 33 * time.Second, 356, 8, false, int64(10 * time.Second)},
		{"it ended too, the heap due again at once", 34 * time.Second, 356, 9, false, 1},
		{"and that one", 35 * time.Second, 100, 10, false, own},
	} {
		heap, cycles = c.heap, c.cycles
		if p.byClock(began.Add(c.after), func() bool { return c.room }); period != c.want {
			t.Errorf("%s: the period is %v, want %v", c.what, time.Duration(period), time.Duration(c.want))
		}
	}

	heap = 400
	on := true
	s := New(Config{GCBetweenTicks: func() bool { return true }, GCClock: func() bool { return on }})
	s.gcPace = p
	p.due = func() bool { return false }
	if s.gcBetween(); period == own {
		t.Error("the server asked for no collection by the clock")
	}
	on = false
	if s.gcBetween(); period != own {
		t.Errorf("the switch went off and the period is still %v", time.Duration(period))
	}
}

// A runner says when its next tick is due while it waits for it, so that a collection does not start right before it (roomForGC).
func TestARunnerSaysWhenItsNextTickIsDue(t *testing.T) {
	s := started(t)
	m := &countingMatch{id: gamehost.MatchID{1}}
	r := runMatch(s, m, 1)
	for deadline := time.Now().Add(5 * time.Second); m.ticks.Load() < 2; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the match did not tick")
		}
	}
	due := time.Unix(0, r.nextDue.Load())
	if ahead := time.Until(due); r.nextDue.Load() == 0 || ahead > s.cfg.TickInterval+50*time.Millisecond || ahead < -50*time.Millisecond {
		t.Errorf("the runner's next tick is due %v from now, want within a tick (%v)", ahead, s.cfg.TickInterval)
	}
}
