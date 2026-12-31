// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/graph"
)

func TestOwnerTimersKeepQueueOrderAndSkipLocalEvents(t *testing.T) {
	remote := &State{Node: &graph.Node{}}
	local := &State{Node: &graph.Node{ClientOnly: true}}
	server := &State{Node: &graph.Node{ServerOnly: true}}
	i := &Instance{queue: []*Event{
		{Time: 10, Kind: Timer, State: local},
		{Time: 20, Kind: Timer, State: remote},
		{Time: 30, Kind: Timer, State: remote, Transient: true},
		{Time: 40, Kind: Timer, State: server},
		{Time: 50, Kind: StateOp, Op: Finish, State: remote},
		{Time: 60, Kind: StateOp, Op: Begin, State: remote},
		{Time: 70, Kind: Timer, State: remote},
	}}
	var times []int
	for event := range i.Timers {
		times = append(times, event.Time)
	}
	if !slices.Equal(times, []int{20, 50, 70}) {
		t.Fatalf("owner event times %v", times)
	}
	count := 0
	for range i.Timers {
		count++
		break
	}
	if count != 1 {
		t.Fatalf("stopping after one timer delivered %d", count)
	}
}
