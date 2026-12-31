// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"strconv"
	"time"

	"openwatch/internal/gamehost"
)

// fullMatchSeats is the size of the match fullMatchCores was measured on.
const fullMatchSeats = 12

// fullMatchCores is what a full match in a fight is counted as taking of the machine. It is not what it uses, but where its ticks start to
// skip: a match ticks on one goroutine, its ticks come in bursts (a hero swap's graphs, a fight's events), and the collector takes a
// quarter of the threads while it marks. MEASURED, tools/capacity.py run, 2026-11-25, 12 players a match fighting, their events (hero
// swaps, kills) at the pace of the live server's matches (LOAD_EVENTS_EVERY=12), 60 s, GOMAXPROCS 4, 8 and 16 on a 16-core machine: a
// match alone takes 0.45 cores, and each takes more with every match beside it (0.53 at 4, 0.66 at 8, 0.80 at 16, on 16 threads); their
// ticks skip 0.09%, 0.25% and 0.30% at 3, 6 and 8 matches on 4, 8 and 16 threads, and 1.08%, 1.28% and 2.62% at 4, 8 and 16, one match
// a thread. Live server, 2026-11-25: a real match's ticks and datagrams take 6.6 to 7.2 ms of the 16, 0.42 to 0.45 cores; a Practice
// Range 3.1 ms. The 2026-11-07 figures behind it came from matches that never fought (players never spawned in that load test).
const fullMatchCores = 1.0

// EnvMatchesPerCore is the switch for a host who takes on more full matches than one a core (1, the default, to 2). It moves the count of
// cores alone: the running matches' skips and the memory refuse a new match as before. MEASURED, tools/capacity.py run, 2026-12-28, a
// fight's pace, 60 s, simulated players and no game beside it: 24 matches on 16 cores skipped 0.02 to 0.04% of their ticks, and with
// EnvHostPlays on 8 cores 14 matches 0.00% and 16 matches 0.25%.
const EnvMatchesPerCore = "OW174_MATCHES_PER_CORE"

// matchesPerCore is EnvMatchesPerCore's value; 1 when it is not set or not one of 1 to 2.
func (s *Server) matchesPerCore() float64 {
	if s.cfg.MatchesPerCore != nil {
		if n, err := strconv.ParseFloat(s.cfg.MatchesPerCore(), 64); err == nil && n >= 1 && n <= 2 {
			return n
		}
	}
	return 1
}

// baseMemory is the live heap with the game's data and no match, and matchMemory what a full match in a fight adds to it at most. MEASURED,
// the capacity run of fullMatchCores: the live heap grows as a match's heroes load (a hero swap loads the new hero's graphs and data)
// and then holds (4 matches for 1 h, 2026-11-25, held flat). With the compact reel keys (observers/reelkeys.go), the same run again the
// same day: the live heap at the end 1562 MB at 4 matches, 2261 at 8, 3948 at 16, and the highest of its windows 4077 MB at 16, 202 MB
// a match over about 840 MB (1212 MB at 1 match), counted as 205. The highest is counted: a match let in past the memory there is makes
// the collector run without pause, and past the machine's memory the system ends the process, every match with it. One game a match
// read whole frames in the same process (a few MB). Before the compact keys the run held 8204 MB at 16 (460 MB a match): the keys of
// 13 s held every snapshot of them. The 2026-11-07 figure, 240 MB, came from matches whose players never spawned. With the graph
// data's copies decoded as one (data.ShareIdentical), the same run on 2026-12-02 (90 s each, the highest window): 850 MB at 1 match,
// 1348 at 4, 2039 at 8, 2841 at 12, 3787 at 16, about 195 MB a match; main's 1 match the same day 1069. The base is the 1-match
// figure less a match, 645, counted as 650.
const (
	baseMemory  = 650 << 20
	matchMemory = 205 << 20
)

// memoryShare is how much of the memory limit the live heap may come to. The heap needs room over what is live, or the collector runs
// without pause as the limit nears: at 45% of an 8 GiB limit it took 0.27 cores, at 65% 1.08 (the same test, 8 and 13 matches).
// MEASURED, tools/capacity.py run, 2026-11-28, a fight's pace (LOAD_EVENTS_EVERY=12), 60 s, a 4 GiB limit (an 8 GB machine's) on 16
// threads: at 0.75 the guard let in 10 matches, whose collector took 1.43 cores (11 collections a 10 s window) and whose ticks skipped
// 2.79%; at 0.6, 7 matches, 0.39 cores, 4 collections, 0.31% skipped; at 0.5, 5 matches, 0.18 cores, 0.16%. Without the limit near (16
// matches under 16 GiB) the collector took 0.21 cores and the ticks skipped 1.46%.
const memoryShare = 0.6

// maxSkipped is the share of its ticks the median running match (the lower of the middle two) may skip in its last window and a new match
// still come. It is what the players of those matches feel, whatever the count of cores says. A full machine slows every match alike:
// MEASURED, the capacity run of fullMatchCores, each window's lower median skipped about as much as the mean (2.1 to 2.7% against 2.4 to
// 2.8% at 16 matches on 16 threads), while a match that stalls on its own work, a hero swap's graphs or a bot match's AI, stands out past
// the median: test server, 2026-11-24, a lone Practice Range at 2.7%, and a bot match at 8.3% beside two at 1.0 and 0.0, read full while
// 3 of 16 cores were counted and goroutines waited for a thread 0.8 ms at most. Skips refuse only on a machine that is taken (busyShare,
// maxThreadWait): matches that stall at once, each on its own work, are no sign of a full one.
const maxSkipped = 0.02

// busyShare is the share of the cores matches may reserve that the running matches' last windows took, at which their skips read the
// machine full. MEASURED, the capacity run of fullMatchCores: matches that skipped 1.1 to 1.3% of their ticks took about half the
// threads (2.1 of 4, 5.4 of 8, 8.8 of 16), and on 16 threads their goroutines got a thread at once (p99 0.66 ms at most, at 16 matches
// skipping 2.6%: each tick takes longer beside the others, as they share the caches and the memory), so the thread wait alone does not
// show it. The test server's own stalls came at 3 of 16.
const busyShare = 0.5

// maxThreadWait is how long goroutines may wait for a thread, p99 over the server's last 10 s (processStats), and the machine not read
// as contended: a skipping match whose goroutines get a thread at once stalls on its own work. INFERRED: the test server's idle windows,
// 2026-11-24, were at most 0.79 ms; a runnable goroutine on a machine whose threads are all taken waits for a time slice, 10 ms.
const maxThreadWait = 2 * time.Millisecond

// collectEvery is how often a refusal for memory may collect the garbage to read a live heap that has seen the matches that ended
// (admitFresh): a collection takes a quarter of the threads from the matches while it marks.
const collectEvery = 10 * time.Second

// collectGarbage and lastCollection are the runtime's collection and when its last one ended; the tests replace them.
var (
	collectGarbage = runtime.GC
	lastCollection = func() time.Time { return gcStats().LastGC }
)

// Capacity is what decides how many matches this machine takes on. Zero values take the measured default and the machine's cores.
type Capacity struct {
	Cores          int     // the cores to count on; 0: the machine's, a core with two hardware threads being one (each match's tick work grows with every match added even while there are cores to spare: 24 ms alone, 30 at 4, 38 at 8)
	FullMatchCores float64 // what a full match costs; 0: fullMatchCores
	Share          float64 // the share of the cores matches may reserve; 0: all of them, as what a full match costs has the collector and the reader in it
	MaxMatches     int     // the most matches at once whatever they cost, the host's choice (--max-matches); 0: no such limit
	// Memory is the live heap and the limit on the process's memory, in bytes, a limit of 0 for none; nil: the runtime's.
	Memory func() (live, limit uint64)
}

// runtimeMemory is the runtime's live heap, as of its last collection, and its memory limit.
func runtimeMemory() (live, limit uint64) {
	sample := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(sample)
	if sample[0].Value.Kind() == metrics.KindUint64 {
		live = sample[0].Value.Uint64()
	}
	if set := debug.SetMemoryLimit(-1); set != math.MaxInt64 {
		limit = uint64(set)
	}
	return live, limit
}

// share is what a match of so many seats costs by the measured figure. A smaller match's frames go to fewer viewers, so it costs less per
// seat than a full one, never more.
func (c Capacity) share(seats int) float64 {
	return c.FullMatchCores * float64(min(seats, fullMatchSeats)) / fullMatchSeats
}

// PhysicalMemory is the machine's memory in bytes; 0 when it is not known. A container's own limit is ContainerMemory.
func PhysicalMemory() uint64 { return physicalMemory() }

// ContainerMemory is the memory limit of the cgroup the process runs in (a container's, Linux), in bytes; 0 when there is none.
func ContainerMemory() uint64 { return containerMemory() }

// FineClock has the process's clock read to a millisecond or better where the system's is coarser (fineClock).
func FineClock() error { return fineClock() }

// PhysicalCores is the machine's cores, a core with two hardware threads being one; 0 when it is not known.
func PhysicalCores() int { return physicalCores() }

func (c Capacity) resolved() Capacity {
	if c.Cores <= 0 {
		c.Cores = min(runtime.GOMAXPROCS(0), runtime.NumCPU())
		if physical := physicalCores(); physical > 0 {
			c.Cores = min(c.Cores, physical)
		}
	}
	if c.FullMatchCores <= 0 {
		c.FullMatchCores = fullMatchCores
	}
	if c.Share <= 0 {
		c.Share = 1
	}
	if c.Memory == nil {
		c.Memory = runtimeMemory
	}
	return c
}

// seatsOf is how many players a match can come to hold, which is what it reserves room for: one that starts half empty fills up.
func seatsOf(spec gamehost.MapSpec, players int) int {
	return max(players, spec.TeamSizes[0]+spec.TeamSizes[1], 1)
}

// admit reserves room for a new match, or says why there is none. It asks no running match anything: each publishes what it took at the
// end of its window (publishCost), so that a refusal cannot make any of them late. A match counts for what it reserved or what it took,
// the more of the two. The first match is always let in: a machine too small for a full match still plays better than it refuses. The
// caller gives the reservation to a runner or back (admitted).
func (s *Server) admit(seats int) (float64, error) {
	if s.detached {
		return 0, nil // offline replay: what a recording ran, it runs
	}
	c, perCore := s.capacity()
	s.mu.Lock()
	defer s.mu.Unlock()
	cost := c.share(seats)
	if err := s.refusal(c, perCore, cost, nil, 0); err != nil {
		return 0, err
	}
	s.admitting += cost
	s.admittingMatches++
	return cost, nil
}

// capacity is what the machine holds now, and how many full matches a core of it takes.
func (s *Server) capacity() (Capacity, float64) {
	c := s.cfg.Capacity.resolved()
	if physical := physicalCores(); s.cfg.Capacity.Cores <= 0 && physical > 0 {
		c.Cores = min(c.Cores, s.coresLeft(physical))
	}
	return c, s.matchesPerCore()
}

// refusal is why there is no room for a match that costs cost, nil when there is. An admin's match (admitPriority) reads it as it is
// without the matches in without, and with so many matches' memory taken off the live heap (freed). The caller holds s.mu.
func (s *Server) refusal(c Capacity, perCore, cost float64, without []*runner, freed int) error {
	used, reserved, matches, taken := s.admitting, s.admitting, s.admittingMatches, 0.0
	var skips []float64
	for _, r := range s.abandoned { // its goroutine and its memory are still there
		used += r.reserved
		reserved += r.reserved
	}
	for _, r := range s.runners {
		if _, yields := s.yields[r.id]; yields || r.reserved == 0 || r.ended.Load() || slices.Contains(without, r) {
			continue
		}
		live := r.liveCores()
		used += max(r.reserved, live)
		reserved += r.reserved
		taken += live
		matches++
		skips = append(skips, r.skipShare())
	}
	usable := float64(c.Cores) * c.Share
	if c.MaxMatches > 0 && matches >= c.MaxMatches {
		return fmt.Errorf("%w: the host allows %d matches at once (--max-matches)", gamehost.ErrMatchLimit, c.MaxMatches)
	}
	if room := usable * perCore; matches > 0 && used+cost > room {
		return fmt.Errorf("%w: %d matches count for %.1f of the %.1f full matches %d cores may hold (%s), and this one would add %.1f",
			gamehost.ErrNoCores, matches, used/c.FullMatchCores, room/c.FullMatchCores, c.Cores, EnvMatchesPerCore, cost/c.FullMatchCores)
	}
	wait := time.Duration(math.Float64frombits(s.threadWait.Load()) * float64(time.Second))
	// a match that goes takes its part of the load with it, which the windows of the others have not seen yet
	if skipped := lowerMedian(skips); len(without) == 0 && len(skips) > 1 && skipped > maxSkipped && (taken >= busyShare*usable || wait > maxThreadWait) {
		return fmt.Errorf("%w: half of the %d running matches skip %.1f%% of their ticks or more, over the %.0f%% a new match may come at, while they take %.1f of the %.1f cores matches may use and goroutines waited for a thread p99 %.2f ms",
			gamehost.ErrBusy, len(skips), 100*skipped, 100*maxSkipped, taken, usable, ms(wait))
	}
	if live, limit := c.Memory(); matches > 0 && limit > 0 {
		// The live heap is as of the last collection and has not seen the matches being made, and a made match grows as its heroes load:
		// matches made together would each pass on the same old figure. So each counts for what its seats are expected to hold, or the
		// live heap counts, the more of the two.
		held := baseMemory + uint64(reserved/c.FullMatchCores*matchMemory)
		live -= min(live, uint64(freed)*matchMemory)
		if after := max(live+uint64(s.admittingMatches)*matchMemory, held) + matchMemory; float64(after) > memoryShare*float64(limit) {
			return fmt.Errorf("%w: %d matches hold %d MB live, and this one would take the heap past %.0f%% of the %d MB limit (--max-ram sets the limit)",
				gamehost.ErrNoMemory, matches, live>>20, 100*memoryShare, limit>>20)
		}
	}
	return nil
}

// lowerMedian is the lower of the middle two of shares (the middle one of an odd count), 0 for none: half of them are as much or more.
func lowerMedian(shares []float64) float64 {
	if len(shares) == 0 {
		return 0
	}
	slices.Sort(shares)
	return shares[(len(shares)-1)/2]
}

// admitFresh is admit, but a refusal for memory on a live heap read before a match's runner let go of it asks again after a collection:
// the runtime's figure is as of its last one, which can be two minutes old. Off the ticks: it runs on the call's goroutine, and only a
// match ending since the last collection, at most once in collectEvery, makes one; for an admin's match (priority) each does, as others
// would be cancelled for the room.
func (s *Server) admitFresh(seats int, priority bool) (float64, error) {
	read := time.Now()
	cost, err := s.admit(seats)
	if errors.Is(err, gamehost.ErrNoMemory) && s.collectStale(read, priority) {
		cost, err = s.admit(seats)
	}
	return cost, err
}

// collectStale collects the garbage when the live heap read at read has not seen a match that ended, and reports whether a collection
// has ended since read (this one or another's), so that the heap is worth reading again. With soon it does not wait for collectEvery.
func (s *Server) collectStale(read time.Time, soon bool) bool {
	s.collecting.Lock()
	defer s.collecting.Unlock()
	last := lastCollection()
	if last.After(read) {
		return true
	}
	s.mu.Lock()
	gone := s.runnerGone
	s.mu.Unlock()
	if !gone.After(last) || !soon && time.Since(s.collected) < collectEvery {
		return false
	}
	s.collected = time.Now()
	collectGarbage()
	return true
}

// admitted ends the reservation's time as a match being made: r, already listed, has it from now on, or nobody when r is nil.
func (s *Server) admitted(cost float64, r *runner) {
	if s.detached {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.admitting -= cost
	s.admittingMatches--
	if r != nil {
		r.reserved = cost
		s.placeMatches() // by what it takes, now that is known
	}
}

// publishCost is the share of a core the runner's last window took, for admit to read. Its own goroutine calls it after each tick.
func (r *runner) publishCost(share float64) { r.cost.Store(math.Float64bits(share)) }

func (r *runner) liveCores() float64 { return math.Float64frombits(r.cost.Load()) }

// publishSkipped is the share of its ticks the runner's last window skipped, for admit to read. Its own goroutine calls it after each tick.
func (r *runner) publishSkipped(share float64) { r.skipped.Store(math.Float64bits(share)) }

func (r *runner) skipShare() float64 { return math.Float64frombits(r.skipped.Load()) }
