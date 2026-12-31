// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"runtime"
	"runtime/metrics"
	"sync"
	"sync/atomic"
	"time"
)

// EnvGCBetweenTicks is the switch (off) that leaves the garbage collector to start its collections where the heap reaches the
// runtime's trigger, inside a tick as often as not, instead of between the ticks (gcPacer).
const EnvGCBetweenTicks = "OW174_GC_BETWEEN_TICKS"

// EnvGCClock is the switch (off) that has the collections take every idle thread again (gcPacer.byClock).
const EnvGCClock = "OW174_GC_CLOCK"

// gcPeriod is the runtime's forcegcperiod: the age of the last collection, in ns, at which its clock starts another. Nil in a build
// without the tag owgcclock (gcclock.go).
var gcPeriod *int64

// gcRoom is the least time to every runner's next tick a collection starts in: its start holds what runs beside it some 9 ms
// (MEASURED 2026-12-19: the datagrams handled after a tick in e2e.TestPerfFight), which must not land in a tick.
const gcRoom = 9 * time.Millisecond

// gcStartShare is how far from the live heap to the runtime's goal the heap may grow before a collection starts between the ticks:
// short of where the runtime starts one itself (gcLastShare), so that it seldom gets to.
const gcStartShare = 0.6

// gcLastShare is how far of the way a collection may still start between the ticks: short of the runtime's own start, at 45/64
// (0.70) of the way at the earliest (runtime.gcControllerState.trigger, Go 1.27), with room for the heap the runtime counts
// before its objects fill it (the spans each P holds). Past it the runtime's collection may run already; runtime.GC would wait
// for that one and then run a whole second one right behind it, whose start can land in a tick.
const gcLastShare = 0.68

// gcAnywayShare is how far of the way a collection by the clock starts with no room before every tick: many matches seldom leave one.
const gcAnywayShare = 0.64

// gcPacer starts the garbage collector's collections between the ticks. A collection that starts inside a tick holds that tick up:
// in the 60 s fight of e2e.TestPerfFight paced as the server paces it (PERF_FIGHT_PACE=on), the tick where the runtime started one
// took 17.4 and 20.1 ms with its datagrams, in 2 of 2 runs. Started between the ticks (PERF_FIGHT_GC=between), a collection runs
// 40 to 110 ms on beside the ticks after it and adds 4 to 8 ms to them: the slowest of those took 14.7, 18.2 and 18.1 ms with its
// datagrams (14.2 ms the tick alone), in 3 runs. The runtime's own trigger stays: a heap that grows before the ticks leave a gap
// still gets its collection.
type gcPacer struct {
	running atomic.Bool
	mu      sync.Mutex // the samples
	samples []metrics.Sample
	due     func() bool // heapDue, or a test's stand-in

	// A collection by the clock (byClock), under mu.
	look   func() (live, goal, heap, cycles uint64) // readHeap, or a test's stand-in
	rest   int64                                    // gcPeriod's own value
	asked  bool                                     // gcPeriod is set for a collection that has not ended
	cycles uint64                                   // the collections that ended
	ended  time.Time                                // when the last was seen to have
}

func newGCPacer() *gcPacer {
	p := &gcPacer{samples: []metrics.Sample{{Name: "/gc/heap/live:bytes"}, {Name: "/gc/heap/goal:bytes"}, {Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/gc/cycles/total:gc-cycles"}}, ended: time.Now()}
	if gcPeriod != nil {
		p.rest = atomic.LoadInt64(gcPeriod)
	}
	p.due, p.look = p.heapDue, p.readHeap
	return p
}

// byClock has the runtime's clock start a collection when one is due. A collection that the heap or runtime.GC starts takes a quarter of
// the threads and every idle one; the clock's takes the quarter alone (runtime.gcControllerState.startCycle, Go 1.27). An idle thread
// that marks looks for other work in its own queue and the shared one only (runtime.pollWork), so a match that was ready behind a busy
// thread waited: MEASURED 2026-12-30 on a live server, 20 matches on 32 threads, in the 100 ms of a collection 15 to 23 threads marked
// and 9 to 12 matches waited for one. gcPeriod is set to the last collection's age, so the clock starts one now and none behind it.
func (p *gcPacer) byClock(now time.Time, idle func() bool) {
	if !p.mu.TryLock() {
		return
	}
	defer p.mu.Unlock()
	live, goal, heap, cycles := p.look()
	if cycles != p.cycles {
		p.cycles, p.ended = cycles, now
		p.release()
	}
	if p.asked {
		return
	}
	if goal > live && (heap >= live+uint64(float64(goal-live)*gcAnywayShare) || gcDue(live, goal, heap) && idle()) {
		p.asked = true
		atomic.StoreInt64(gcPeriod, max(int64(now.Sub(p.ended)), 1))
	}
}

// readHeap is the live heap the last collection left, the heap the runtime collects at, the heap now and the collections that ended.
func (p *gcPacer) readHeap() (live, goal, heap, cycles uint64) {
	metrics.Read(p.samples)
	return p.samples[0].Value.Uint64(), p.samples[1].Value.Uint64(), p.samples[2].Value.Uint64(), p.samples[3].Value.Uint64()
}

// clockOff gives the runtime's clock its own period back when a switch went off after a collection was asked for.
func (p *gcPacer) clockOff() {
	if p.mu.TryLock() {
		p.release()
		p.mu.Unlock()
	}
}

// release gives the runtime's clock its own period back. The caller holds mu.
func (p *gcPacer) release() {
	if p.asked {
		p.asked = false
		atomic.StoreInt64(gcPeriod, p.rest)
	}
}

// between starts a collection when one is due and idle says no tick runs now. It returns at once: the collection runs on a
// goroutine of its own, beside the ticks that follow.
func (p *gcPacer) between(idle func() bool) {
	if p.running.Load() || !p.mu.TryLock() {
		return
	}
	defer p.mu.Unlock()
	if !p.due() || !idle() {
		return
	}
	p.running.Store(true)
	go func() {
		defer p.running.Store(false)
		runtime.GC()
	}()
}

// heapDue reads the heap and reports whether a collection is due (gcDue). The caller holds mu.
func (p *gcPacer) heapDue() bool {
	live, goal, heap, _ := p.readHeap()
	return gcDue(live, goal, heap)
}

// gcDue reports whether a heap of heap bytes has grown gcStartShare of the way from live, the live heap the last collection
// left, to goal, the heap the runtime collects at, and not yet gcLastShare of it.
func gcDue(live, goal, heap uint64) bool {
	way := float64(goal - live)
	return goal > live && heap >= live+uint64(way*gcStartShare) && heap < live+uint64(way*gcLastShare)
}

// gcBetween is called when a runner waits for its next tick: it starts a collection, when one is due, if no runner is in a tick or a
// call and none has its next tick due within gcRoom. By the clock (byClock) one starts without that room too, once the heap is at
// gcAnywayShare.
func (s *Server) gcBetween() {
	on, clock := s.cfg.GCBetweenTicks, s.cfg.GCClock
	between := on != nil && on()
	room := func() bool { return s.roomForGC(time.Now()) }
	if between && gcPeriod != nil && (clock == nil || clock()) {
		s.gcPace.byClock(time.Now(), room)
		return
	}
	s.gcPace.clockOff()
	if between {
		s.gcPace.between(room)
	}
}

// roomForGC reports whether no runner is in a tick or a call at now and none has its next tick due within gcRoom of it. A runner
// that has not said when its next is due (an offline server's, stepped by its caller) leaves the room to the caller (Idle).
func (s *Server) roomForGC(now time.Time) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.runners {
		if r.workBegan.Load() != 0 {
			return false
		}
		if due := r.nextDue.Load(); due != 0 && time.Unix(0, due).Sub(now) < gcRoom {
			return false
		}
	}
	return true
}
