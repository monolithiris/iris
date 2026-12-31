// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"fmt"
	"math/bits"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// EnvMatchCaches is the switch (off) that lets the matches run on every processor, instead of each on those behind one of the machine's
// last-level caches (placeMatches).
const EnvMatchCaches = "OW174_MATCH_CACHES"

// EnvHostPlays is the switch (on) for a host who plays on the same machine: the whole server, its matches too, keeps to one half of the
// processors and leaves the other to the game (makeRoom, serverHalf), and it takes on matches for those cores alone. MEASURED 2026-12-27, e2e TestLoadMatches on a Ryzen 9955HX3D: 12 full matches on
// the 8 cores with the small one skipped 0.00 to 0.01% of their ticks.
const EnvHostPlays = "OW174_HOST_PLAYS"

// cpuSet is a set of logical processors, a bit each.
type cpuSet [16]uint64

func (c *cpuSet) add(cpu int) {
	if cpu >= 0 && cpu < len(c)*64 {
		c[cpu/64] |= 1 << (cpu % 64)
	}
}

func (c cpuSet) and(o cpuSet) cpuSet {
	for i := range c {
		c[i] &= o[i]
	}
	return c
}

func (c cpuSet) or(o cpuSet) cpuSet {
	for i := range c {
		c[i] |= o[i]
	}
	return c
}

func (c cpuSet) count() int {
	n := 0
	for _, w := range c {
		n += bits.OnesCount64(w)
	}
	return n
}

// cache is a last-level cache: the processors behind it that this process may use, and its size in bytes.
type cache struct {
	cpus cpuSet
	size int
}

// parseCPUList reads Linux's list of processors, "0-7,16-23".
func parseCPUList(list string) (cpus cpuSet) {
	for _, part := range strings.Split(list, ",") {
		from, to, ranged := strings.Cut(part, "-")
		first, err := strconv.Atoi(from)
		if err != nil {
			continue
		}
		last := first
		if ranged {
			if last, err = strconv.Atoi(to); err != nil {
				continue
			}
		}
		for cpu := first; cpu <= min(last, len(cpus)*64-1); cpu++ {
			cpus.add(cpu)
		}
	}
	return cpus
}

// fewestCPUs is how many processors each cache needs for matches to be kept to them.
const fewestCPUs = 4

// usableCaches are the caches with a processor of allowed (the process's own), the largest first: a match placed first takes the best.
// None when there are fewer than two: then every match has the same cache wherever it runs. None either when one has fewer processors than
// fewestCPUs (a virtual machine that shows a cache for each processor, a container with a few threads of one): a match kept to those could
// not move to a free one.
func usableCaches(all []cache, allowed cpuSet) []cache {
	var out []cache
	for _, c := range all {
		if c.cpus = c.cpus.and(allowed); c.cpus.count() > 0 {
			out = append(out, c)
		}
	}
	if len(out) < 2 || slices.ContainsFunc(out, func(c cache) bool { return c.cpus.count() < fewestCPUs }) {
		return nil
	}
	slices.SortStableFunc(out, func(a, b cache) int { return b.size - a.size })
	return out
}

// serverHalf are the processors the server keeps to while the host plays: those behind the machine's smaller last-level caches, up to half
// of allowed, as Windows gives a game the cores with the large one; on a machine with one such cache the last half of its cores, whole
// cores, as a game on the other thread of a match's core slows both. Of a processor with fast and slow cores the slow ones come last.
// None when there is nothing to halve or the system does not tell.
func serverHalf(caches []cache, cores []cpuSet, allowed cpuSet) (half cpuSet) {
	parts := make([]cpuSet, 0, max(len(caches), len(cores)))
	for _, c := range caches {
		parts = append(parts, c.cpus)
	}
	if len(parts) == 0 {
		for _, core := range cores {
			if core = core.and(allowed); core.count() > 0 {
				parts = append(parts, core)
			}
		}
	}
	for i := len(parts) - 1; i > 0; i-- { // the first stays the game's
		if half.count() > 0 && half.count()+parts[i].count() > allowed.count()/2 {
			break
		}
		half = half.or(parts[i])
	}
	return half
}

// findCaches reads the machine's caches for the matches (placeMatches) and says in the log what it found.
func (s *Server) findCaches() {
	s.allCPUs = allowedCPUs()
	s.caches = usableCaches(lastLevelCaches(), s.allCPUs)
	s.half = serverHalf(s.caches, coreCPUs(), s.allCPUs)
	if len(s.caches) == 0 {
		return
	}
	var each []string
	for _, c := range s.caches {
		each = append(each, fmt.Sprintf("%d MB for %d threads", c.size>>20, c.cpus.count()))
	}
	s.cfg.Log.Infof("[game] Each match keeps to one of the processor's %d caches: %s", len(s.caches), strings.Join(each, ", "))
}

// placeMatches gives each running match a last-level cache to keep to, the same load for each processor (the cores the matches
// reserved): a new one to the cache with the least, and when one ended a match moves over where that evens them out. A match that
// wandered between two caches read its own state from the other or from memory. MEASURED 2026-12-27, e2e TestLoadMatches, 16 full
// matches on a Ryzen 9955HX3D (two caches, 96 and 32 MB, 8 cores each), 60 s: a match took 0.41 cores in 3 of 3 runs against 0.49 in 2
// of 2, a tick 3.8 ms against 4.6. The caller holds mu.
func (s *Server) placeMatches() {
	if len(s.caches) == 0 {
		return
	}
	loads := make([]float64, len(s.caches))
	for _, r := range s.runners {
		if at := r.cache.Load(); at > 0 {
			loads[at-1] += r.weight()
		}
	}
	with := func(at int, more float64) float64 { return (loads[at] + more) / float64(s.caches[at].cpus.count()) }
	least := func(more float64) int { // the cache with the least for each processor once it has more too
		best := 0
		for at := range loads {
			if with(at, more) < with(best, more) {
				best = at
			}
		}
		return best
	}
	for _, r := range s.runners {
		if r.cache.Load() == 0 {
			at := least(r.weight())
			r.cache.Store(int32(at + 1))
			loads[at] += r.weight()
		}
	}
	for range s.runners { // each move leaves them more even
		most := 0
		for at := range loads {
			if with(at, 0) > with(most, 0) {
				most = at
			}
		}
		i := slices.IndexFunc(s.runners, func(r *runner) bool {
			return int(r.cache.Load()) == most+1 && with(least(r.weight()), r.weight()) < with(most, 0)-0.001
		})
		if i < 0 {
			return
		}
		at := least(s.runners[i].weight())
		loads[most] -= s.runners[i].weight()
		loads[at] += s.runners[i].weight()
		s.runners[i].cache.Store(int32(at + 1))
	}
}

// weight is what the runner's match counts for in placeMatches: the cores it reserved, and a little for one that reserved none.
func (r *runner) weight() float64 { return max(r.reserved, 0.05) }

// keepToCache puts the runner's goroutine on the processors of the cache placeMatches gave its match, on a thread of its own; with the
// switch off, on every processor again. It runs on the runner's goroutine, before each of its waits. A thread whose processors changed
// stays the goroutine's until both end: no other goroutine must get it.
func (r *runner) keepToCache() {
	s := r.server
	if len(s.caches) == 0 {
		return
	}
	moved := s.confined.Load() // makeRoom has put this thread, as every other, on the processors it chose
	want := r.cache.Load()
	if on := s.cfg.MatchCaches; on == nil || !on() || moved%2 != 0 {
		want = 0
	}
	if moved != r.confined {
		r.confined, r.keptTo = moved, 0
	}
	if want == r.keptTo {
		return
	}
	if r.keptTo == 0 && !r.locked {
		runtime.LockOSThread()
		r.locked = true
	}
	r.keptTo = want // a refused call is not asked again on every wait
	cpus := s.allCPUs
	if want > 0 {
		cpus = s.caches[want-1].cpus
	}
	if err := setThreadCPUs(cpus); err != nil {
		s.cfg.Log.Warnf("[game] a match does not keep to its cache: %v", err)
	}
}

// goFirst has the system run the match's thread before the process's others, the garbage collector's among them, which else held a
// match's processor for up to a time slice; not while the host plays, as it goes before a game's threads too. MEASURED 2026-12-28, e2e
// TestLoadMatches on a Ryzen 9955HX3D, 60 s with 12 collections, 3 alternated pairs: 24 matches skipped 4, 11 and 5 ticks in all against
// 12, 13 and 14; 16 matches on 8 cores 98, 102 and 114 against 131, 153 and 144. It runs where keepToCache does.
func (r *runner) goFirst() {
	if runtime.GOOS != "windows" { // setThreadFirst does nothing elsewhere, and a locked thread costs a handoff on every wake
		return
	}
	want := r.server.confined.Load()%2 == 0
	if want == r.goesFirst {
		return
	}
	if !r.locked {
		runtime.LockOSThread()
		r.locked = true
	}
	r.goesFirst = want // a refused call is not asked again on every wait
	if err := setThreadFirst(want); err != nil {
		r.server.cfg.Log.Warnf("[game] a match's thread does not go before the others: %v", err)
	}
}

// makeRoom is EnvHostPlays: it puts the process on its half of the processors when the switch is turned on, and back on
// every one when it is turned off. run's goroutine calls it every second.
func (s *Server) makeRoom() {
	on := s.cfg.HostPlays != nil && s.cfg.HostPlays()
	if on == s.playing {
		return
	}
	s.playing = on
	if s.half.count() == 0 {
		if on {
			s.cfg.Log.Warnf("[game] %s does nothing here: the machine has one core, or the system does not tell its cores", EnvHostPlays)
		}
		return
	}
	if !on && s.confined.Load()%2 == 0 {
		return // it was refused
	}
	cpus := s.allCPUs
	if on {
		cpus = s.half
	}
	if err := s.confine(cpus); err != nil {
		s.cfg.Log.Warnf("[game] the server does not make room for a game: %v", err)
		return
	}
	s.confined.Add(1) // odd while it is confined
	if on {
		s.cfg.Log.Infof("[game] The server keeps to %d of its %d threads and leaves the rest to a game (%s)", cpus.count(), s.allCPUs.count(), EnvHostPlays)
	} else {
		s.cfg.Log.Infof("[game] The server uses all its %d threads again (%s)", cpus.count(), EnvHostPlays)
	}
}

// confineProcess puts every thread of the process on cpus, and runs Go code on no more threads than those.
func (s *Server) confineProcess(cpus cpuSet) error {
	if err := setProcessCPUs(cpus); err != nil {
		return err
	}
	if s.procs == 0 {
		s.procs = runtime.GOMAXPROCS(0)
	}
	runtime.GOMAXPROCS(min(s.procs, cpus.count()))
	return nil
}

// coresLeft is how many of cores (the machine's) the server has while it leaves room for a game.
func (s *Server) coresLeft(cores int) int {
	if s.confined.Load()%2 == 0 {
		return cores
	}
	return max(cores*s.half.count()/s.allCPUs.count(), 1)
}
