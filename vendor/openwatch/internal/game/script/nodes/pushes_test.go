// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// pushWorld is a world with a mover for every entity that keeps the velocity entries its movement actions hang.
type pushWorld struct {
	runtime.BaseWorld
	entries []mover.VelocityEntry
}

func (w *pushWorld) MovementOf(uint32) (nodes.Movement, bool) {
	return nodes.Movement{Velocity: [3]float64{1, 0, 0}}, true
}

func (w *pushWorld) Push(entries []mover.VelocityEntry) bool {
	w.entries = append(w.entries, entries...)
	return true
}

// A movement action's minimum speeds (kinds 2 and 3) are the mover's entries of kinds 3 and 4 with the action's operation and
// vector, not remapped against the velocity as kinds 1 and 4 are.
func TestAMovementActionsMinimumSpeedsAreAtLeastEntries(t *testing.T) {
	t.Parallel()
	vector := `{"$": "STUConfigVarVec3", "m_value": {"x": 0, "y": 6, "z": 2}}`
	op := func(kind string) string {
		return `{"$": "STUStatescriptActionMovementModOp_Set_Vec", "m_val": ` + vector + `, "m_vec": ` + kind + `}`
	}
	w := &pushWorld{}
	entryThen(t, w, actionNode(1, stuname.STUStatescriptActionMovementMod, `, "m_isAction": 1, "m_ops": [`+op("2")+`, `+op("3")+`]`), nil)
	if len(w.entries) != 2 {
		t.Fatalf("entries %+v, want two", w.entries)
	}
	for i, kind := range []int{mover.KindAtLeast, mover.KindAtLeast3D} {
		e := w.entries[i]
		if e.Kind != kind || e.Op != mover.OpSet || e.Vec != [3]float64{0, 6, 2} {
			t.Fatalf("entry %d: %+v, want kind %d, set, (0, 6, 2)", i, e, kind)
		}
	}
}

// A clamp cap naming only its lower bound leaves the upper open: evaluates an unset m_minVal as FLT_MIN and an
// unset m_maxVal as FLT_MAX (the empties of the maximum and minimum caps), not 0.
func TestAMovementActionsClampWithOneBoundLeavesTheOtherOpen(t *testing.T) {
	t.Parallel()
	low := `{"$": "STUStatescriptActionMovementModOp_Clamp_Float", "m_minVal": {"$": "STUConfigVarFloat", "m_value": -100}, "m_float": 2}`
	high := `{"$": "STUStatescriptActionMovementModOp_Clamp_Float", "m_maxVal": {"$": "STUConfigVarFloat", "m_value": 5}, "m_float": 2}`
	w := &pushWorld{}
	entryThen(t, w, actionNode(1, stuname.STUStatescriptActionMovementMod, `, "m_isAction": 1, "m_ops": [`+low+`, `+high+`]`), nil)
	if len(w.entries) != 2 {
		t.Fatalf("entries %+v, want two", w.entries)
	}
	if e := w.entries[0]; e.Op != mover.OpClamp || e.Value != -100 || e.Value2 != 3.4028234663852886e38 {
		t.Fatalf("low-only clamp %+v, want [-100, FLT_MAX]", e)
	}
	if e := w.entries[1]; e.Value != 1.1754943508222875e-38 || e.Value2 != 5 {
		t.Fatalf("high-only clamp %+v, want [FLT_MIN, 5]", e)
	}
}
