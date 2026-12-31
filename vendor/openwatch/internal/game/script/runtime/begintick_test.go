// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// beginTicker is a tickLog that goes on the tick list at its begin, as an Ability does.
type beginTicker struct{ tickLog }

func (b beginTicker) OnBegin() { b.Ticks() }

// Catches: a state begun mid-frame waiting for a later update to tick. The begin stores -1 as the last tick time
// (+0x58) and the tick pass after the drain ticks every state whose stamp is not the update's time, so a state
// begun in an update ticks in it, wherever in the frame it falls. LIVE probe 2026-11-15: Genji's 0x304 n98 Ability begun
// at 38982 (frame 2436, 38976..38991) ticked and started at 38982.
func TestAStateBegunMidFrameTicksInItsOwnUpdate(t *testing.T) {
	t.Parallel()
	c := NewComponent(Config{Names: &expr.Names{}})
	c.FrameMS = 16
	i := &Instance{Comp: c, ID: 1, Initialized: true}
	c.instances.set(i.ID, i)
	var at []int
	st := &State{Inst: i, Node: &graph.Node{}}
	st.H = beginTicker{tickLog{Base{st}, &at}}
	c.Now = 2436*16 + 6
	st.Begin(0)
	i.Update()
	if len(at) != 1 || at[0] != c.Now {
		t.Fatalf("the state begun at %d ticked at %v, want [%d]", c.Now, at, c.Now)
	}
}
