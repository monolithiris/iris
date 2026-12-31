// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/gamehost"
)

func cpus(list string) cpuSet { return parseCPUList(list) }

func TestLinuxsListOfProcessorsIsRead(t *testing.T) {
	if got, want := cpus("0-2,64,x,70-71"), (cpuSet{0b111, 0b11000001}); got != want {
		t.Errorf("read %b, want %b", got, want)
	}
}

// The caches the matches are shared out to are those this process may use, the largest first, and none when it may use only one.
func TestTheMatchesGetTheCachesThisProcessMayUse(t *testing.T) {
	small, large := cache{cpus("8-15"), 32 << 20}, cache{cpus("0-7"), 96 << 20}
	for _, c := range []struct {
		name    string
		all     []cache
		allowed cpuSet
		want    []cache
	}{
		{"both", []cache{small, large}, cpus("0-15"), []cache{large, small}},
		{"a part of each", []cache{small, large}, cpus("4-11"), []cache{{cpus("4-7"), 96 << 20}, {cpus("8-11"), 32 << 20}}},
		{"seven of one and one of the other", []cache{small, large}, cpus("1-8"), nil},
		{"one cache for each processor", []cache{{cpus("0"), 16 << 20}, {cpus("1"), 16 << 20}, {cpus("2"), 16 << 20}, {cpus("3"), 16 << 20}}, cpus("0-3"), nil},
		{"one of them", []cache{small, large}, cpus("8-15"), nil},
		{"one cache", []cache{large}, cpus("0-15"), nil},
		{"unknown processors", []cache{small, large}, cpuSet{}, nil},
	} {
		if got := usableCaches(c.all, c.allowed); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// Each new match goes to the cache with the least on it, and when matches ended the others are evened out, a match of many seats against
// several small ones.
func TestTheMatchesAreSharedOutEvenlyToTheCaches(t *testing.T) {
	s := &Server{caches: []cache{{cpus: cpus("0-7")}, {cpus: cpus("8-15")}}}
	on := func() (out [2]int) {
		for _, r := range s.runners {
			out[r.cache.Load()-1]++
		}
		return out
	}
	start := func(cores float64) {
		s.runners = append(s.runners, &runner{server: s, reserved: cores})
		s.placeMatches()
	}
	for range 8 {
		start(1)
	}
	if on() != [2]int{4, 4} {
		t.Fatalf("eight matches lie %v on the caches", on())
	}
	s.runners = slices.DeleteFunc(s.runners, func(r *runner) bool { return r.cache.Load() == 1 }) // all of the first cache's end
	s.placeMatches()
	if on() != [2]int{2, 2} {
		t.Errorf("the four left lie %v on the caches", on())
	}
	before := []int32{}
	for _, r := range s.runners {
		before = append(before, r.cache.Load())
	}
	s.placeMatches()
	for i, r := range s.runners {
		if r.cache.Load() != before[i] {
			t.Errorf("match %d moved though they were even", i)
		}
	}
	s.runners = nil
	start(1)
	for range 4 {
		start(0.25)
	}
	if on() != [2]int{1, 4} {
		t.Errorf("a full match and four small ones lie %v on the caches", on())
	}
}

// Catches: caches of different sizes given as many matches each, six full ones on the 4 cores of the smaller. The load for each processor
// is what is evened out, as matches start and as they end.
func TestALargerCacheGetsMoreOfTheMatches(t *testing.T) {
	s := &Server{caches: []cache{{cpus: cpus("0-7")}, {cpus: cpus("8-23")}}} // 4 and 8 cores of two threads
	on := func() (out [2]int) {
		for _, r := range s.runners {
			out[r.cache.Load()-1]++
		}
		return out
	}
	for range 12 {
		s.runners = append(s.runners, &runner{server: s, reserved: 1})
		s.placeMatches()
	}
	if on() != [2]int{4, 8} {
		t.Errorf("twelve matches lie %v on the caches", on())
	}
	ended := 0
	s.runners = slices.DeleteFunc(s.runners, func(r *runner) bool { // six of the larger cache's end
		if r.cache.Load() == 2 && ended < 6 {
			ended++
			return true
		}
		return false
	})
	s.placeMatches()
	if on() != [2]int{2, 4} {
		t.Errorf("the six left lie %v on the caches", on())
	}
}

// A running match's goroutine goes to the processors of its cache, and back to every one when the switch is turned off.
func TestARunnerKeepsToItsMatchsCacheUntilTheSwitchIsOff(t *testing.T) {
	s := started(t)
	all := allowedCPUs()
	var one cpuSet
	for cpu := range len(all) * 64 {
		if all[cpu/64]>>(cpu%64)&1 != 0 {
			one.add(cpu)
			break
		}
	}
	if one.count() == 0 {
		t.Skip("this system places no threads")
	}
	var on atomic.Bool
	on.Store(true)
	s.cfg.MatchCaches = on.Load
	s.mu.Lock()
	s.caches, s.allCPUs = []cache{{cpus: one}, {cpus: one}}, all // no match runs yet
	s.mu.Unlock()
	r := runMatch(s, &countingMatch{id: gamehost.MatchID{1}}, 1)
	keeps := func(want int32) {
		t.Helper()
		got := int32(-1)
		for deadline := time.Now().Add(5 * time.Second); got != want; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("the match keeps to cache %d, want %d", got, want)
			}
			asked := make(chan int32, 1)
			r.calls <- func() { asked <- r.keptTo }
			got = <-asked
		}
	}
	keeps(1)
	on.Store(false)
	keeps(0)
	on.Store(true)
	keeps(1)
}

// The half the server keeps to while the host plays, on the processors hosts have.
func TestTheServersHalfIsWholeCoresAndNotTheLargeCaches(t *testing.T) {
	pairs := func(n int) (cores []cpuSet) { // n cores of two threads, numbered side by side (Windows)
		for i := range n {
			cores = append(cores, cpus(fmt.Sprintf("%d-%d", 2*i, 2*i+1)))
		}
		return cores
	}
	apart := func(n int) (cores []cpuSet) { // the same, a core's second thread n further on (Linux)
		for i := range n {
			cores = append(cores, cpus(fmt.Sprintf("%d,%d", i, i+n)))
		}
		return cores
	}
	hybrid := append(pairs(6), cpus("12"), cpus("13"), cpus("14"), cpus("15")) // 6 fast cores of two threads and 4 slow ones of one
	for _, c := range []struct {
		name    string
		caches  []cache
		cores   []cpuSet
		allowed cpuSet
		want    cpuSet
	}{
		{"two caches, one large", []cache{{cpus("0-15"), 96 << 20}, {cpus("16-31"), 32 << 20}}, pairs(16), cpus("0-31"), cpus("16-31")},
		{"four caches of three cores", []cache{{cpus("0-5"), 16 << 20}, {cpus("6-11"), 16 << 20}, {cpus("12-17"), 16 << 20}, {cpus("18-23"), 16 << 20}}, pairs(12), cpus("0-23"), cpus("12-23")},
		{"one cache, 8 cores", nil, pairs(8), cpus("0-15"), cpus("8-15")},
		{"one cache, 8 cores on Linux", nil, apart(8), cpus("0-15"), cpus("4-7,12-15")},
		{"fast and slow cores", nil, hybrid, cpus("0-15"), cpus("8-15")},
		{"three cores", nil, pairs(3), cpus("0-5"), cpus("4-5")},
		{"a process kept to 4 of 8 cores", nil, pairs(8), cpus("0-7"), cpus("4-7")},
		{"two cores of one thread", nil, []cpuSet{cpus("0"), cpus("1")}, cpus("0-1"), cpus("1")},
		{"one core", nil, pairs(1), cpus("0-1"), cpuSet{}},
		{"not told", nil, nil, cpuSet{}, cpuSet{}},
	} {
		if got := serverHalf(c.caches, c.cores, c.allowed); got != c.want {
			t.Errorf("%s: %b, want %b", c.name, got, c.want)
		}
	}
	// this machine's cores are what physicalCores counts, and no processor is in two
	if cores := coreCPUs(); len(cores) > 0 {
		var all cpuSet
		threads := 0
		for _, core := range cores {
			all, threads = all.or(core), threads+core.count()
		}
		if len(cores) != physicalCores() || all.count() != threads || all.and(allowedCPUs()) != allowedCPUs() {
			t.Errorf("%d cores of %d processors, %d counted: %b", len(cores), threads, physicalCores(), cores)
		}
	}
}

// While the host plays, a match leaves the cache it had and new ones are taken on for the cores left alone; after it all is as before. A
// system that refuses changes nothing.
func TestTheServerMakesRoomForTheHostsGame(t *testing.T) {
	all, small := cpus("0-15"), cpus("8-15")
	var plays, refuses atomic.Bool
	var put []cpuSet
	s := &Server{cfg: started(t).cfg, caches: []cache{{all.and(cpus("0-7")), 96 << 20}, {small, 32 << 20}}, allCPUs: all, half: small}
	s.cfg.MatchCaches, s.cfg.HostPlays = func() bool { return true }, plays.Load
	s.confine = func(cpus cpuSet) error {
		if refuses.Load() {
			return errors.New("refused")
		}
		put = append(put, cpus)
		return nil
	}
	r := &runner{server: s, locked: true, keptTo: 1} // its thread is on the first cache already
	r.cache.Store(1)
	for i, step := range []struct {
		plays, refuses bool
		kept           int32
		put            []cpuSet
		cores          int
	}{
		{false, false, 1, nil, 8}, {true, true, 1, nil, 8}, {false, false, 1, nil, 8},
		{true, false, 0, []cpuSet{small}, 4}, {true, false, 0, []cpuSet{small}, 4}, {false, false, 0, []cpuSet{small, all}, 8},
	} {
		plays.Store(step.plays)
		refuses.Store(step.refuses)
		s.makeRoom()
		if i == 5 {
			s.cfg.MatchCaches = nil // this test's own thread stays where it is
		}
		r.keepToCache()
		if r.keptTo != step.kept || !slices.Equal(put, step.put) || s.coresLeft(8) != step.cores {
			t.Errorf("step %d: the match keeps to cache %d, the process was put on %v, %d of 8 cores; want %+v", i, r.keptTo, put, s.coresLeft(8), step)
		}
	}
}

// A running match's thread goes before the process's others, on a machine with one cache too, but not while the host plays.
func TestAMatchsThreadGoesFirstUnlessTheHostPlays(t *testing.T) {
	s := started(t)
	r := runMatch(s, &countingMatch{id: gamehost.MatchID{1}}, 1)
	if runtime.GOOS != "windows" { // setThreadFirst does nothing here, so the match's goroutine keeps no thread of its own
		asked := make(chan bool, 1)
		r.calls <- func() { asked <- r.goesFirst || r.locked }
		if <-asked {
			t.Errorf("the match's thread is locked to go first where the system cannot put it first")
		}
		return
	}
	for i, want := range []bool{true, false, true} {
		if i > 0 {
			s.confined.Add(1)
		}
		got := !want
		for deadline := time.Now().Add(5 * time.Second); got != want; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("step %d: the match's thread goes first %v, want %v", i, got, want)
			}
			asked := make(chan bool, 1)
			r.calls <- func() { asked <- r.goesFirst && r.locked }
			got = <-asked
		}
	}
	runtime.LockOSThread() // left locked: the thread ends with the test
	if err := setThreadFirst(true); err != nil {
		t.Errorf("the system refuses: %v", err)
	}
}

// Every thread of the process can be put on processors, the ones it has among them.
func TestTheProcessGoesToTheProcessorsItHas(t *testing.T) {
	all := allowedCPUs()
	if all.count() == 0 {
		t.Skip("this system places no threads")
	}
	if err := setProcessCPUs(all); err != nil || allowedCPUs() != all {
		t.Errorf("%v, now %b, before %b", err, allowedCPUs(), all)
	}
}
