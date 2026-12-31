// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"fmt"
	"sort"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// forEachClass is the For each item state (STUStatescriptStateForEachValue): its per-element scopes are made by each client itself.
const forEachClass = stuname.STUStatescriptStateForEachValue

// ScopeRule marks the log line of a frame CheckWireParents refuses (match benches fail on it).
const ScopeRule = "for-each scope sent"

// CheckWireParents rejects any replicated instance whose parent state is a For-Each-Value state:
// per-element for-each scopes are instantiated locally by each peer (runtime.CreateScope) and must not be replicated.
func CheckWireParents(store *graph.Store, graphs map[int]int, parents map[int]*[2]int) error {
	ids := make([]int, 0, len(parents))
	for id := range parents {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		p := parents[id]
		if p == nil {
			continue
		}
		pg, ok := graphs[p[0]]
		if !ok {
			continue // checkWireParents (statescript) refuses a parent outside the list
		}
		g := store.Graph(pg)
		if g == nil {
			continue
		}
		if n := g.State(p[1]); n != nil && n.Class == forEachClass {
			return fmt.Errorf("instance %d (graph %04X) has for-each state %d of instance %d (graph %04X, node %d) as its parent: "+
				"for-each scopes are local and must never be replicated", id, graphs[id], p[1], p[0], pg, n.Pos)
		}
	}
	return nil
}
