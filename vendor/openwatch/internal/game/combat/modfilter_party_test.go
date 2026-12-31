// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// partyWorld answers every combat modifier's filter on the other party of a strike with pass, and notes who it was asked
// about.
type partyWorld struct {
	runtime.BaseWorld
	asked []uint32
}

func (w *partyWorld) PassesFilter(_ data.Object, entity uint32, _ *runtime.Instance) (pass, known bool) {
	w.asked = append(w.asked, entity)
	return true, true
}

// Catches: a combat modifier's filter on the other party skipped when that party is missing while the other is there, then
// answered "not settled" (so applied) for the missing party. The client's modifier answer skips the filter only when
// both the target and the source fail validation; with a valid target and an authored received-damage
// filter (+0x138) it loads the source, valid or not, and hands it to the component's filter test (the component filter call
// ), which for a candidate it finds in no entity map, as the invalid id, answers 0, so the
// modifier is left out whatever the filter's condition says. A valid source is the world's to answer. The modifier is the
// deflection's damage taken factor (0x03A3, the one CombatModFilter with m_receivedDamageFilter there).
func TestACombatModifiersFilterIsNotPassedByAMissingParty(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	g := store.Graph(0x03A3)
	if g == nil {
		t.Fatal("no graph 03A3")
	}
	world := &partyWorld{}
	comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x50, World: world, Registry: nodes.New(), Graphs: store})
	inst, err := comp.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var state *runtime.State
	for _, n := range g.Nodes {
		if filter, ok := n.Fields[sourceFilterField].(data.Object); ok && n.Class == modClass && !runtime.FilterFieldEmpty(filter) {
			state = inst.State(n.State)
			break
		}
	}
	if state == nil {
		t.Fatal("03A3 has no combat modifier with a received-damage filter")
	}
	if admits(state, true, 0, 0x50) {
		t.Error("a strike with no source on a valid target passed the filter, want the missing source refused")
	}
	if !admits(state, true, 0x60, 0x50) || len(world.asked) != 1 || world.asked[0] != 0x60 {
		t.Errorf("a valid source: the world was asked about %v, want 0x60 once and its pass", world.asked)
	}
	world.asked = nil
	if !admits(state, true, 0, 0) || len(world.asked) != 0 {
		t.Errorf("a strike with neither party was tested against the filter (asked %v), want it skipped", world.asked)
	}
}
