// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/logx"
)

// overrunMatch's every tick takes longer than a tick.
type overrunMatch struct{ endingMatch }

func (m *overrunMatch) Update(float64, int, int) { time.Sleep(20 * time.Millisecond) }

// While the ticks run over their interval, the datagrams still get their turn: twelve games send about twelve datagrams per tick, so a
// server that takes one datagram between two ticks falls further behind for as long as they last, and the commands it runs are ever older
// (a load run of 2026-11-02: 74 s old).
func TestDatagramsDoNotPileUpWhileTicksRunLong(t *testing.T) {
	s := New(Config{Log: logx.New(io.Discard)})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	const route = 7
	runMatch(s, &overrunMatch{}, route)
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: s.Port()})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	const sent = 200
	for i := 0; i < sent; i++ {
		if _, err := conn.Write(datagramOf(route)); err != nil { // no link of the match has it: its handling counts it
			t.Fatal(err)
		}
		time.Sleep(100 * time.Microsecond) // the read goroutine keeps up: none is lost before the match's own queue
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && s.drops.count[dropUnknown].Load() < sent {
		time.Sleep(5 * time.Millisecond)
	}
	if got := s.drops.count[dropUnknown].Load(); got < sent {
		t.Fatalf("%d of %d datagrams handled a second after they came, the ticks taking 20 ms", got, sent)
	}
}

// orderMatch notes at each tick how many datagrams the server had handled (dropUnknown: no link has them) and how late the tick began.
type orderMatch struct {
	endingMatch
	s     *Server
	r     atomic.Pointer[runner]
	ticks chan tickNote
}

type tickNote struct {
	handled uint64
	late    time.Duration
}

func (m *orderMatch) Update(float64, int, int) {
	n := tickNote{handled: m.s.drops.count[dropUnknown].Load(), late: -1}
	if r := m.r.Load(); r != nil {
		n.late = r.lastLate
	}
	select {
	case m.ticks <- n:
	default:
	}
}

// A due tick goes before the datagrams that wait while they are fresh: draining twelve games' queue first began the ticks late,
// and their frames went out at a phase that wandered past the client's interpolation. They are handled right after
// it, before the next tick. Datagrams that waited past tickFirstWait go first, and the due slot is given up for them: the tick
// after them begins on its own slot, not late.
// Catches: a queue of fresh datagrams drained before a due tick; old datagrams left waiting for a late tick.
func TestADueTickGoesBeforeFreshDatagrams(t *testing.T) {
	for _, c := range []struct {
		name   string
		waited time.Duration // how long the queued datagrams waited
		before uint64        // of them, handled before the tick
	}{{"fresh", 0, 0}, {"stale", 60 * time.Millisecond, 100}} {
		t.Run(c.name, func(t *testing.T) {
			s := started(t)
			m := &orderMatch{s: s, ticks: make(chan tickNote, 256)}
			const route, queued = 7, 100
			m.r.Store(runMatch(s, m, route))
			r := m.r.Load()
			tick := func() tickNote {
				t.Helper()
				select {
				case n := <-m.ticks:
					return n
				case <-time.After(time.Second):
					t.Fatal("no tick in a second")
				}
				return tickNote{}
			}
			tick()
			r.do(func() {
				time.Sleep(40 * time.Millisecond) // a tick comes due
				for len(m.ticks) > 0 {
					<-m.ticks
				}
				for range queued {
					r.inbox <- datagram{data: datagramOf(route), read: time.Now().Add(-c.waited)}
				}
			})
			first, second := tick(), tick()
			if first.handled != c.before {
				t.Errorf("%d of %d datagrams that waited %v handled before the due tick, want %d", first.handled, queued, c.waited, c.before)
			}
			if second.handled != queued {
				t.Errorf("%d of %d datagrams handled before the tick after it", second.handled, queued)
			}
			if c.waited > 0 && first.late > 10*time.Millisecond {
				t.Errorf("the tick after the old datagrams began %v late: its slot was not given up for them", first.late)
			}
		})
	}
}

// gridMatch stalls in its first tick and notes the latest tick it was told the grid reached (GridTicker) and the tick after the stall.
type gridMatch struct {
	endingMatch
	stall    atomic.Int64 // nanoseconds the next tick takes
	stalled  atomic.Int64 // the tick that stalled
	after    atomic.Int64 // the tick after it
	told     atomic.Int64
	stalling chan struct{} // closed when the stall begins
}

func (m *gridMatch) Update(_ float64, tick, _ int) {
	if d := m.stall.Swap(0); d > 0 {
		m.stalled.Store(int64(tick))
		close(m.stalling)
		time.Sleep(time.Duration(d))
		return
	}
	m.after.CompareAndSwap(0, int64(tick))
}

func (m *gridMatch) GridTick(tick int) { m.told.Store(int64(tick)) }

// A match is told the tick the server's grid has reached when a datagram comes: after a tick of 300 ms its own tick is 19 behind
// the clients' frames, and the pace judged their commands against it, dropping those more than the client's lead ahead
// (match.GridTick). The tick told is at least the grid's when the datagram came, and no later than the tick after the stall.
// Catches: a match left with its stalled tick for the datagrams of the stall.
func TestAMatchIsToldTheGridsTickAfterAStall(t *testing.T) {
	s := started(t)
	m := &gridMatch{stalling: make(chan struct{})}
	m.stall.Store(int64(300 * time.Millisecond))
	const route = 7
	runMatch(s, m, route)
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: s.Port()})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	<-m.stalling
	time.Sleep(150 * time.Millisecond)
	if _, err := conn.Write(datagramOf(route)); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline) && m.after.Load() == 0; {
		time.Sleep(5 * time.Millisecond)
	}
	stalled, told, after := m.stalled.Load(), m.told.Load(), m.after.Load()
	if told < stalled+9 || told > after {
		t.Errorf("told the grid at tick %d for a datagram 150 ms into the stall of tick %d, want %d to %d (the tick after it)", told, stalled, stalled+9, after)
	}
}

// At most maxPassed due slots in a row are given up for the datagrams, and the ticks skip their numbers: a queue whose commands
// alone take longer than the ticks' interval still leaves the match its ticks.
// Catches: every due slot given up while old datagrams wait, a match that never ticks; a given-up slot whose number is run later.
func TestTheDatagramsGiveUpAtMostMaxPassedSlotsInARow(t *testing.T) {
	r := New(Config{Log: logx.New(io.Discard)}).newRunner()
	due, tick := time.Now().Add(-time.Millisecond), r.tick
	r.inbox <- datagram{data: datagramOf(7), read: due.Add(-time.Second)}
	r.passed = maxPassed
	if next := r.takeWaiting(due); !next.Equal(due) || !r.holding || r.tick != tick {
		t.Fatalf("after %d slots given up, the next due at %v (want %v) and the datagram held %v: the tick should go first", maxPassed, next, due, r.holding)
	}
	r.passed = 0
	if next := r.takeWaiting(due); !next.After(time.Now()) || r.holding || r.tick != tick+1 || r.passed != 1 {
		t.Errorf("the slot not given up for a datagram that waited 1 s: next in %v, held %v, tick %d (want %d), %d passed", time.Until(next), r.holding, r.tick, tick+1, r.passed)
	}
}

// The grid's tick a datagram is told with: the latest tick's while the next is not due, else the next's and one for each slot since.
func TestTheGridsTickCountsTheSlotsSinceTheNextWasDue(t *testing.T) {
	r := New(Config{Log: logx.New(io.Discard)}).newRunner()
	m := &gridMatch{}
	r.match, r.tick = m, 100
	next := time.Now()
	for _, c := range []struct {
		at   time.Duration
		want int64
	}{{-time.Millisecond, 100}, {0, 101}, {15 * time.Millisecond, 101}, {17 * time.Millisecond, 102}, {40 * time.Millisecond, 103}} {
		r.tellGrid(next.Add(c.at), next)
		if got := m.told.Load(); got != c.want {
			t.Errorf("a datagram %v after the next tick was due told the grid at %d, want %d", c.at, got, c.want)
		}
	}
}
