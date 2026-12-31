// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The TrackTargets count's test after commit 5e64802f (tracktargets_test.go).

// searchWorld answers every search with its list.
type searchWorld struct {
	runtime.BaseWorld
	found []uint32
}

func (w *searchWorld) SearchTargets(s *runtime.State) ([]uint32, bool) {
	return append([]uint32(nil), w.found...), true
}

// Catches: a TrackTargets state that names its second output variable (m_out_CountOnly) not given the number of targets it holds,
// 0 included: the mine's arming search reads it as "more than none" and has no list.
func TestATrackTargetsStateCountsWhatItFindsInItsSecondOutputVariable(t *testing.T) {
	t.Parallel()
	w := &searchWorld{found: []uint32{attacker, bystander}}
	c, inst := componentOf(t, victim, w, storeOf(t, graphJSON(1, []int{0}, nil,
		node(0, 0, "STUStatescriptStateTrackTargets", `, "m_allowTargetsToBeRemoved": `+boolVar(1)+`, "m_out_CountOnly": `+dynamicVar(13)))), nil)
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	if got := varOf(inst, 13); got != 2 {
		t.Fatalf("the count %v, want 2", got)
	}
	w.found = nil
	for frame := 1; frame <= 3; frame++ {
		c.RunFrame(frame, nil)
	}
	if got := varOf(inst, 13); got != 0 {
		t.Fatalf("after the targets left the count %v, want 0", got)
	}
}

// Catches: a TrackTargets state whose search finds nobody leaving its list variable absent. The client's scan (
// ) writes the list, empty too, whenever the variable is absent or holds no array; the server's
// absent #375 made Wrecking Ball's client undo and rerun its Fireball list write every frame of the claw (ds6).
func TestATrackTargetsStateThatFindsNobodyWritesAnEmptyList(t *testing.T) {
	t.Parallel()
	w := &searchWorld{}
	c, inst := componentOf(t, victim, w, storeOf(t, graphJSON(1, []int{0}, nil,
		node(0, 0, "STUStatescriptStateTrackTargets", `, "m_out_Targets": `+dynamicVar(375)))), nil)
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	got, ok := varOf(inst, 375).(expr.Array)
	if !ok || len(got) != 0 {
		t.Fatalf("the list %#v, want an empty list", varOf(inst, 375))
	}
}

// Catches: a TrackTargets state that compares its scan with its own last write instead of with what its list variable holds.
// The client's scan reads the variable into its held list each time and writes when an entity joined it, so a
// list another node cleared is written again at the next scan: Wrecking Ball's ball clear (0x1203 n197 -> n196) emptied
// #468 and the server never refilled it while the client did (wb5).
func TestATrackTargetsStateRefillsAListAnotherNodeCleared(t *testing.T) {
	t.Parallel()
	w := &searchWorld{found: []uint32{attacker}}
	c, inst := componentOf(t, victim, w, storeOf(t, graphJSON(1, []int{0}, nil,
		node(0, 0, "STUStatescriptStateTrackTargets", `, "m_allowTargetsToBeRemoved": `+boolVar(1)+`, "m_out_Targets": `+dynamicVar(468)))), nil)
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	if got, ok := varOf(inst, 468).(expr.Array); !ok || len(got) != 1 {
		t.Fatalf("the list %#v, want the attacker", varOf(inst, 468))
	}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 468}, true, expr.Array{})
	for frame := 1; frame <= 3; frame++ {
		c.RunFrame(frame, nil)
	}
	got, ok := varOf(inst, 468).(expr.Array)
	if !ok || len(got) != 1 || got[0] != (expr.Entity{ID: attacker}) {
		t.Fatalf("after another node cleared it the list %#v, want the attacker again", varOf(inst, 468))
	}
}
