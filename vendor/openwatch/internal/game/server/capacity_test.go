// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"context"
	"errors"
	"io"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
	"openwatch/internal/testutil"
)

// A match that takes more than it reserved counts for what it takes: small by its seats, it can still fill a core.
func TestAMatchCountsForWhatItTakes(t *testing.T) {
	s := &Server{cfg: Config{Capacity: Capacity{Cores: 2, FullMatchCores: 1, Share: 1}}}
	r := &runner{reserved: 0.25}
	s.runners = []*runner{r}
	if cost, err := s.admit(fullMatchSeats); err != nil {
		t.Fatalf("0.25 of 2 reserved: %v", err)
	} else {
		s.admitted(cost, nil)
	}
	r.publishCost(1.5)
	if _, err := s.admit(fullMatchSeats); !errors.Is(err, gamehost.ErrNoCores) {
		t.Fatalf("1.5 of 2 taken, a full match more: %v", err)
	}
}

// Catches: EnvMatchesPerCore not raising how many full matches come, a value that is none of it changing the count, or a raised count
// letting a match in past the running ones' skips.
func TestTheHostRaisesTheMatchesACoreTakes(t *testing.T) {
	for value, want := range map[string]int{"": 4, "1": 4, "1.5": 6, "2": 8, "0": 4, "9": 4, "NaN": 4, "many": 4} {
		s := &Server{cfg: Config{Capacity: Capacity{Cores: 4, FullMatchCores: 1, Share: 1}, MatchesPerCore: func() string { return value }}}
		for {
			cost, err := s.admit(fullMatchSeats)
			if err != nil {
				if !errors.Is(err, gamehost.ErrNoCores) {
					t.Errorf("%q: %v, want no cores", value, err)
				}
				break
			}
			r := &runner{reserved: cost}
			s.runners = append(s.runners, r)
			s.admitted(cost, r)
		}
		if len(s.runners) != want {
			t.Errorf("%q: %d full matches on 4 cores, want %d", value, len(s.runners), want)
		}
	}
	s := &Server{cfg: Config{Capacity: Capacity{Cores: 4, FullMatchCores: 1, Share: 1}, MatchesPerCore: func() string { return "2" }}}
	for range 4 {
		r := &runner{reserved: 1}
		r.publishCost(0.5)
		r.publishSkipped(2 * maxSkipped)
		s.runners = append(s.runners, r)
	}
	if _, err := s.admit(fullMatchSeats); !errors.Is(err, gamehost.ErrBusy) {
		t.Errorf("four matches skip on half of 4 cores: %v, want the server busy", err)
	}
}

// contended is a thread wait the machine has when its threads are all taken.
const contended = 4 * maxThreadWait

func (s *Server) waitedForThreads(d time.Duration) { s.threadWait.Store(math.Float64bits(d.Seconds())) }

// Catches: a match let in on the count of cores while the running ones skip ticks: their players pay for it.
func TestNoMatchComesWhileTheRunningOnesSkipTicks(t *testing.T) {
	s := &Server{cfg: Config{Capacity: Capacity{Cores: 64, FullMatchCores: 1, Share: 1}}}
	s.waitedForThreads(contended)
	a, b := &runner{reserved: 1}, &runner{reserved: 1}
	s.runners = []*runner{a, b}
	a.publishSkipped(3 * maxSkipped / 2) // one match's bad window is not counted, so it is let pass
	if cost, err := s.admit(fullMatchSeats); err != nil {
		t.Fatalf("one match's bad window: %v", err)
	} else {
		s.admitted(cost, nil)
	}
	b.publishSkipped(3 * maxSkipped / 2)
	if _, err := s.admit(fullMatchSeats); !errors.Is(err, gamehost.ErrBusy) || !errors.Is(err, gamehost.ErrAtCapacity) {
		t.Fatalf("both skipping: %v, want the server busy", err)
	}
}

// Catches: matches let in until the live heap meets the memory limit, where the collector runs without pause and every match pays; the
// first match always comes, and matches being made count, as the live heap has not seen them yet.
func TestNoMatchComesPastTheMemoryItHasRoomFor(t *testing.T) {
	limit := uint64(8 << 30)
	live := uint64(0)
	s := &Server{cfg: Config{Capacity: Capacity{Cores: 64, Memory: func() (uint64, uint64) { return live, limit }}}}
	live = limit // far past: the first match still comes
	first, err := s.admit(fullMatchSeats)
	if err != nil {
		t.Fatalf("the first match: %v", err)
	}
	s.admitted(first, nil)
	s.runners = []*runner{{reserved: 1}}
	if _, err := s.admit(fullMatchSeats); !errors.Is(err, gamehost.ErrNoMemory) {
		t.Fatalf("a heap past the limit: %v, want the server full", err)
	}
	live = uint64(memoryShare*float64(limit)) - matchMemory - 1 // room for one
	second, err := s.admit(fullMatchSeats)
	if err != nil {
		t.Fatalf("room for one: %v", err)
	}
	if _, err := s.admit(fullMatchSeats); !errors.Is(err, gamehost.ErrAtCapacity) {
		t.Fatalf("no room for a second being made: %v, want the server full", err)
	}
	s.admitted(second, nil)
	limit = 0 // no limit, no such check
	if _, err := s.admit(fullMatchSeats); err != nil {
		t.Fatalf("no memory limit: %v", err)
	}
}

// Catches: matches made one right after another, as a queue does when a server starts, all passing on a live heap that has not seen any of
// them: at a 2 GiB limit four made together skipped 17% of their ticks. A small match counts for its seats, not for a full one.
func TestMatchesMadeTogetherCountBeforeTheHeapSeesThem(t *testing.T) {
	const gb = uint64(1) << 30
	cases := []struct {
		limit uint64
		seats int
		want  int
	}{
		{2 * gb, fullMatchSeats, 1}, // the 1 GB live heap here leaves room for one before 1.2 GB
		{4 * gb, fullMatchSeats, 8},
		{4 * gb, 1, 94}, // a practice range counts for its one seat: 12 for a full match's room
	}
	for _, c := range cases {
		s := &Server{cfg: Config{Capacity: Capacity{Cores: 1000, Memory: func() (uint64, uint64) { return gb, c.limit }}}}
		got := 0
		for got < 100 {
			cost, err := s.admit(c.seats)
			if err != nil {
				break
			}
			s.admitted(cost, nil)
			s.runners = append(s.runners, &runner{reserved: cost})
			got++
		}
		if got != c.want {
			t.Errorf("%d GB, %d seats: %d matches came, want %d", c.limit/gb, c.seats, got, c.want)
		}
	}
}

// Catches: a change to the guard's figures that moves what a common machine takes without anyone seeing it. Each machine has the memory
// limit the server sets on it with no --max-ram (half its memory, app.memoryLimit; a machine sold as 8 GB reports 7.8) and its cores,
// and the live heap of the running matches is what the capacity run measured (baseMemory and matchMemory a match). Full matches.
func TestWhatEachMachineTakes(t *testing.T) {
	const gb = float64(1 << 30)
	cases := []struct {
		ram   float64 // GB the system reports
		cores int
		want  int
		why   error
	}{
		{3.8, 4, 2, gamehost.ErrNoMemory}, // the least limit, 2 GB: two matches, --max-ram for more
		{7.8, 4, 4, gamehost.ErrNoCores},
		{7.8, 8, 8, gamehost.ErrNoCores},
		{7.8, 16, 8, gamehost.ErrNoMemory},
		{15.8, 8, 8, gamehost.ErrNoCores},
		{15.8, 16, 16, gamehost.ErrNoCores},
		{15.8, 32, 20, gamehost.ErrNoMemory},
		{31.8, 16, 16, gamehost.ErrNoCores},
		{31.8, 32, 32, gamehost.ErrNoCores},
		{31.8, 64, 44, gamehost.ErrNoMemory},
	}
	for _, c := range cases {
		limit := uint64(max(c.ram/2, 2) * gb)
		s := &Server{cfg: Config{Capacity: Capacity{Cores: c.cores}}}
		s.cfg.Capacity.Memory = func() (uint64, uint64) { return baseMemory + uint64(len(s.runners))*matchMemory, limit }
		var err error
		for len(s.runners) < 200 {
			var cost float64
			if cost, err = s.admit(fullMatchSeats); err != nil {
				break
			}
			s.admitted(cost, nil)
			r := &runner{reserved: cost}
			r.publishCost(0.8) // what a match took beside 15 others on 16 threads: under what it reserves
			s.runners = append(s.runners, r)
		}
		if len(s.runners) != c.want || !errors.Is(err, c.why) {
			t.Errorf("%.1f GB, %d cores: %d matches, then %v; want %d, then %v", c.ram, c.cores, len(s.runners), err, c.want, c.why)
		}
	}
}

// The cores counted are real ones, whatever hardware threads they have, and never more than the process may use.
func TestCoresAreCounted(t *testing.T) {
	cores := Capacity{}.resolved().Cores
	if cores < 1 || cores > runtime.NumCPU() {
		t.Fatalf("%d cores of %d hardware threads", cores, runtime.NumCPU())
	}
	if p := physicalCores(); p > runtime.NumCPU() {
		t.Fatalf("%d physical cores of %d hardware threads", p, runtime.NumCPU())
	}
	t.Logf("%d physical cores, %d hardware threads, %d counted", physicalCores(), runtime.NumCPU(), cores)
}

// Catches: the host's limit of matches letting in a small match, whose cost alone would fit.
func TestTheHostsLimitCountsMatchesWhateverTheyCost(t *testing.T) {
	s := &Server{cfg: Config{Capacity: Capacity{Cores: 64, MaxMatches: 2}}}
	for range 2 {
		if _, err := s.admit(1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.admit(1); !errors.Is(err, gamehost.ErrMatchLimit) {
		t.Fatalf("a third match within the cores: %v, want the server full", err)
	}
	s.admitted(s.cfg.Capacity.resolved().share(1), nil)
	if _, err := s.admit(1); err != nil {
		t.Fatalf("after one ended: %v", err)
	}
}

// Catches: one match's own stalls read as a full machine. The first two are the skip shares that read full on the test server
// (2026-11-24) while 3 of 16 cores were counted: a lone Practice Range's hero swaps, and a bot match beside two others. Matches that
// stall at once, each on its own work, are let pass on a machine that is not taken; skipping while goroutines wait for a thread, or
// while the matches take half the cores (the capacity run's 16 matches on 16 threads: no thread wait), refuses.
func TestOneMatchsStallsDoNotFillTheMachine(t *testing.T) {
	cases := []struct {
		skips []float64
		full  bool // on a contended machine; an idle one is never full by its skips
	}{
		{[]float64{0.027}, false},
		{[]float64{0.083, 0.010, 0}, false},
		{[]float64{0.083, 0.083, 0}, true},
		{[]float64{0.05, 0.05, 0.05, 0.05}, true},
		{[]float64{0.03, 0.03, 0.03}, true},
		{[]float64{0.094, 0.03, 0.025}, true},
	}
	for _, c := range cases {
		for _, m := range []struct {
			wait  time.Duration
			taken float64 // the share of the 64 cores the matches took
			full  bool
		}{{maxThreadWait / 4, 0.1, false}, {contended, 0.1, true}, {maxThreadWait / 4, busyShare, true}} {
			s := &Server{cfg: Config{Capacity: Capacity{Cores: 64, FullMatchCores: 1, Share: 1}}}
			s.waitedForThreads(m.wait)
			for _, skip := range c.skips {
				r := &runner{reserved: 1}
				r.publishSkipped(skip)
				r.publishCost(m.taken * 64 / float64(len(c.skips)))
				s.runners = append(s.runners, r)
			}
			_, err := s.admit(fullMatchSeats)
			want := c.full && m.full
			if full := errors.Is(err, gamehost.ErrBusy); full != want {
				t.Errorf("skip shares %v, threads waited %v, %.0f%% of the cores taken: %v, want busy %v", c.skips, m.wait, 100*m.taken, err, want)
			}
		}
	}
}

// Catches: a contended machine that the thread wait admit reads does not show. Goroutines that each want a thread for 1 ms at a
// time, 16 of them on 2 threads, each wait for the others' turns.
func TestThreadWaitReadsAContendedMachine(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(2))
	p := newProcessStats()
	p.look(time.Now(), 1)
	end := time.Now().Add(300 * time.Millisecond)
	var working sync.WaitGroup
	for range 16 {
		working.Go(func() {
			for time.Now().Before(end) {
				for began := time.Now(); time.Since(began) < time.Millisecond; {
				}
				runtime.Gosched()
			}
		})
	}
	working.Wait()
	p.look(time.Now(), 1)
	wait := time.Duration(p.waitP99 * float64(time.Second))
	if wait <= maxThreadWait {
		t.Fatalf("16 goroutines on 2 threads waited p99 %v for one, not over %v", wait, maxThreadWait)
	}
	t.Logf("16 goroutines on 2 threads waited p99 %v for one", wait)
}

// Catches: a refusal for memory on a live heap that has not seen the matches that ended, as the runtime's figure is as of its last
// collection: the server collects once and asks again. A heap that is full by a fresh figure collects nothing, and a collection is
// at most once in collectEvery however many matches end.
func TestAStaleHeapDoesNotRefuse(t *testing.T) {
	limit, live := uint64(8<<30), uint64(8<<30)
	collected, collections := time.Now().Add(-time.Minute), 0
	collectGarbage = func() { collections++; live, collected = 1<<30, time.Now() }
	lastCollection = func() time.Time { return collected }
	t.Cleanup(func() { collectGarbage, lastCollection = runtime.GC, func() time.Time { return gcStats().LastGC } })
	s := &Server{cfg: Config{Capacity: Capacity{Cores: 64, Memory: func() (uint64, uint64) { return live, limit }}}}
	s.runners = []*runner{{reserved: 1}}
	if _, err := s.admitFresh(fullMatchSeats, false); !errors.Is(err, gamehost.ErrNoMemory) || collections != 0 {
		t.Fatalf("a full heap, no match ended since the collection: %v after %d collections, want refused after none", err, collections)
	}
	s.runnerGone = time.Now()
	cost, err := s.admitFresh(fullMatchSeats, false)
	if err != nil || collections != 1 {
		t.Fatalf("a heap read before a match ended: %v after %d collections, want admitted after one", err, collections)
	}
	s.admitted(cost, nil)
	live, s.runnerGone = limit, time.Now().Add(time.Millisecond)
	if _, err := s.admitFresh(fullMatchSeats, false); !errors.Is(err, gamehost.ErrNoMemory) || collections != 1 {
		t.Fatalf("another match ended within %v of the collection: %v after %d collections, want refused after one", collectEvery, err, collections)
	}
	collected = time.Now().Add(-time.Second)
	if _, err := s.admitFresh(fullMatchSeats, true); err != nil || collections != 2 {
		t.Fatalf("the same for an admin's match, which would cancel another: %v after %d collections, want admitted after two", err, collections)
	}
}

// Catches: a panic in making a match (call recovers it) keeping its reservation, so that the server reads fuller with each until a restart.
func TestAPanicInMakingAMatchGivesItsRoomBack(t *testing.T) {
	s := New(Config{Log: logx.New(io.Discard), Host: "127.0.0.1", Capacity: Capacity{Cores: 64},
		NewMatch: func(gamehost.MapSpec, uint64, func(Player)) (Match, error) { panic("made to fail") }})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	if _, err := s.CreateMatch(context.Background(), gamehost.MapSpec{TeamSizes: [2]int{6, 6}}, nil, 0); !errors.Is(err, ErrCallFailed) {
		t.Fatalf("a match whose making panics: %v, want ErrCallFailed", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.admitting != 0 || s.admittingMatches != 0 {
		t.Fatalf("after the panic %.2f cores and %d matches stay reserved", s.admitting, s.admittingMatches)
	}
}

// seatPanics is a match whose AddPlayer panics once it has given seats seats.
type seatPanics struct {
	*countingMatch
	seats int
	left  atomic.Int32
}

type seatedPlayer struct {
	Player
	account uint64
}

func (p seatedPlayer) Account() uint64 { return p.account }

func (m *seatPanics) AddPlayer(spec gamehost.PlayerSpec) (Player, error) {
	if m.seats == 0 {
		panic("made to fail")
	}
	m.seats--
	return seatedPlayer{account: spec.Account}, nil
}

func (m *seatPanics) Leave(Player, string) { m.left.Add(1) }

// Catches: a panic in handing out seats (call recovers it) keeping the handoffs already made, for a new match its route and all it
// holds for good, for a running one a seat until the handoff wait is over: they go at the runner's next tick, as when the match refuses.
func TestAPanicInSeatingGivesUpTheHandoffsMade(t *testing.T) {
	players := []gamehost.PlayerSpec{{Account: 1}, {Account: 2}}
	t.Run("a new match", func(t *testing.T) {
		m := &seatPanics{countingMatch: &countingMatch{id: gamehost.MatchID{7}}, seats: 1}
		s := New(Config{Log: logx.New(io.Discard), Host: "127.0.0.1", Capacity: Capacity{Cores: 64},
			NewMatch: func(gamehost.MapSpec, uint64, func(Player)) (Match, error) { return m, nil }})
		if err := s.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Stop)
		if _, err := s.CreateMatch(context.Background(), gamehost.MapSpec{TeamSizes: [2]int{6, 6}}, players, 0); !errors.Is(err, ErrCallFailed) {
			t.Fatalf("a match whose second seat panics: %v, want ErrCallFailed", err)
		}
		testutil.WaitFor(t, "the first player's handoff given up", func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			return m.left.Load() == 1 && len(s.routes) == 0
		})
	})
	t.Run("a running match", func(t *testing.T) {
		s := started(t)
		m := &seatPanics{countingMatch: &countingMatch{id: gamehost.MatchID{8}}, seats: 1}
		r := s.newRunner()
		r.id, r.match = m.id, m
		r.start()
		if _, err := s.JoinMatch(context.Background(), m.id, players); !errors.Is(err, ErrCallFailed) {
			t.Fatalf("a join whose second seat panics: %v, want ErrCallFailed", err)
		}
		testutil.WaitFor(t, "the first player's handoff given up", func() bool { return m.left.Load() == 1 })
	})
}

// After FineClock time.Now moves in steps of a few milliseconds at most: on Windows it moved by up to 10 ms without it, and a
// link's round trips were read that far off (fineClock).
func TestTheClockReadsFinelyAfterFineClock(t *testing.T) {
	testutil.Alone(t) // a thread held off its core for 4 ms under load reads as a step
	if clockAlreadyFine() {
		t.Skip("the clock reads finely without FineClock: not Windows, or another program holds the system's timer at a millisecond already")
	}
	if err := FineClock(); err != nil {
		t.Fatal(err)
	}
	largest := time.Duration(0)
	last := time.Now()
	for end := last.Add(300 * time.Millisecond); last.Before(end); {
		if now := time.Now(); now.After(last) {
			largest, last = max(largest, now.Sub(last)), now
		}
	}
	if largest > 4*time.Millisecond {
		t.Fatalf("the clock moved by %v at once", largest)
	}
}
