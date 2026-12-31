// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package main

import "testing"

// 18C0-shaped: the hero definition launches graph 1 (server); graph 1's client-only node 5 launches graph 2 (18C1), which
// launches graph 3 from an ordinary node; graph 4 is named by graph 1's server node 6 and by graph 2. Graphs 2 and 3 are
// client-only; 4 stays server-run; a graph-level ref (no naming node) of a server graph launches too.
func TestGraphsLaunchedOnlyByClientOnlyNodesAreClientOnly(t *testing.T) {
	t.Parallel()
	launches := map[int][]launch{
		1: {{parent: -1}},
		2: {{parent: 1, nodes: []int{5}}},
		3: {{parent: 2, nodes: []int{0}}},
		4: {{parent: 1, nodes: []int{6}}, {parent: 2, nodes: []int{1}}},
		5: {{parent: 1}},
		6: {{parent: 3}},
	}
	clientNodes := map[int]map[int]bool{1: {5: true}}
	run := serverRun(launches, clientNodes)
	for g, want := range map[int]bool{1: true, 2: false, 3: false, 4: true, 5: true, 6: false} {
		if run[g] != want {
			t.Errorf("graph %d server-run = %v, want %v", g, run[g], want)
		}
	}
}

// A cycle reached only through a client-only node stays client-only (least fixpoint, not "named by a graph that is
// named").
func TestAClientOnlyCycleStaysClientOnly(t *testing.T) {
	t.Parallel()
	launches := map[int][]launch{
		1: {{parent: -1}},
		2: {{parent: 1, nodes: []int{5}}, {parent: 3, nodes: []int{0}}},
		3: {{parent: 2, nodes: []int{0}}},
	}
	run := serverRun(launches, map[int]map[int]bool{1: {5: true}})
	if run[2] || run[3] {
		t.Fatalf("cycle 2<->3 under client-only node: run = %v", run)
	}
}
