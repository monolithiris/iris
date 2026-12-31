// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/script/expr"
)

// drainWith queues count no-op events at each of the times (the component at 0), then drains at now and returns
// whether the instance was stopped and what it logged.
func drainWith(t *testing.T, now int, times map[int]int) (bool, string) {
	t.Helper()
	var log strings.Builder
	c := NewComponent(Config{Names: &expr.Names{}, Log: func(format string, args ...any) { log.WriteString(format) }})
	i := &Instance{Comp: c, ID: 5, Initialized: true}
	for at, count := range times {
		for n := 0; n < count; n++ {
			i.Post(&Event{Time: at, Kind: -1})
		}
	}
	c.Now = now
	i.drain()
	return i.Stopped, log.String()
}

// Catches: the event limit counted over one whole drain instead of per event time. starts its count
// again whenever the next event's time differs from the last one's, so 600 events at 50 ms and
// 600 at 100 ms drained at 100 ms are not "too many"; 1001 at one time are.
func TestDrainLimitIsPerEventTime(t *testing.T) {
	t.Parallel()
	if stopped, log := drainWith(t, 100, map[int]int{50: 600, 100: 600}); stopped || log != "" {
		t.Fatalf("1200 events over two times: stopped=%v log=%q; want neither (count is per time)", stopped, log)
	}
	if stopped, log := drainWith(t, 100, map[int]int{100: eventsPerTime}); stopped {
		t.Fatalf("%d events at one time stopped the instance (%q); the limit is more than %d", eventsPerTime, log, eventsPerTime)
	}
	if stopped, log := drainWith(t, 100, map[int]int{100: eventsPerTime + 1}); !stopped || !strings.Contains(log, "too many events") {
		t.Fatalf("%d events at one time: stopped=%v log=%q; want stopped with \"too many events\"", eventsPerTime+1, stopped, log)
	}
}

// A watcher list keeps the client's order (a removed entry replaced by the last) and a set its adding order, whether they
// search their members or index them (indexFrom): the same as plain lists that do it by hand.
func TestWatcherListsKeepTheirOrderBelowAndAboveTheirIndexLength(t *testing.T) {
	states := make([]*State, 3*indexFrom)
	for k := range states {
		states[k] = &State{Index: k}
	}
	var list watcherList
	var set orderedSet[*State]
	var wantList []watcher
	var wantSet []*State
	for _, s := range states {
		list.add(watcher{s, false})
		list.add(watcher{s, false}) // a second add of a member changes nothing
		set.add(s)
		set.add(s)
		wantList = append(wantList, watcher{s, false})
		wantSet = append(wantSet, s)
		if s.Index%5 == 0 {
			list.removeState(states[s.Index/2])
			set.remove(states[s.Index/2])
			if at := slices.Index(wantList, watcher{states[s.Index/2], false}); at >= 0 {
				wantList[at] = wantList[len(wantList)-1]
				wantList = wantList[:len(wantList)-1]
			}
			if at := slices.Index(wantSet, states[s.Index/2]); at >= 0 {
				wantSet = slices.Delete(wantSet, at, at+1)
			}
		}
		if !slices.Equal(list.items, wantList) || !slices.Equal(set.list(), wantSet) {
			t.Fatalf("after state %d: list %v set %v, want %v and %v", s.Index, list.items, set.list(), wantList, wantSet)
		}
	}
}
