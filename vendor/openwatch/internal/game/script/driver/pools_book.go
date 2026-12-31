// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"slices"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// heldPools are the pools of the HealthPool states that are on. The game builds component 51 this way, its parts come from
// states and the client never writes them: the body graph gives the hero's three, other graphs an ability's or a form's.
type heldPools []heldPool

type heldPool struct {
	key       *runtime.State
	kind      int
	id        uint64 // the identifier the state names (nodes.Pool.ID)
	most, now float64
	counted   bool // the client's flagged sums add it (world.PoolFlags.Counted)
	temporary bool // the state's m_transient (nodes.Pool.Temporary), told with a named part
}

// begin adds a state's pool. A temporary pool cannot refill, so its maximum is what it starts with.
func (h *heldPools) begin(s *runtime.State, p nodes.Pool) {
	if p.Kind < world.HealthPool || p.Kind > world.ShieldsPool || !(p.Most > 0) { // NaN too
		return
	}
	now := min(max(p.Start, 0), p.Most)
	most := p.Most
	if p.Temporary {
		most = now
	}
	*h = append(*h, heldPool{key: s, kind: p.Kind, id: p.ID, most: most, now: now, counted: p.Flags().Counted(), temporary: p.Temporary})
}

// end takes a state's pools away.
func (h *heldPools) end(s *runtime.State) {
	*h = slices.DeleteFunc(*h, func(held heldPool) bool { return held.key == s })
}

// pools are the held pools added up by kind.
func (h heldPools) pools() Pools {
	var p Pools
	for _, part := range h {
		add := func(now, most *[3]float64) {
			now[part.kind] += part.now
			most[part.kind] += part.most
		}
		add(&p.Now, &p.Most)
		if part.counted {
			add(&p.FlaggedNow, &p.FlaggedMost)
		}
		if part.id != 0 {
			p.Named = append(p.Named, NamedPart{ID: part.id, Kind: part.kind, Now: part.now, Most: part.most, Temporary: part.temporary})
		}
	}
	return p
}

// holdPools makes the held pools the body's, until combat tells its own (SetPools).
func (w *BodyWorld) holdPools() {
	if !w.told {
		w.Pools, w.HasPools = w.held.pools(), len(w.held) > 0
	}
}
