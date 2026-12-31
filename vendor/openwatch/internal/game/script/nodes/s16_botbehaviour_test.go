// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// aspectWorld is a world that keeps the movement aspects it is told of, in order, and whether each was on. It takes no AI.
type aspectWorld struct {
	runtime.BaseWorld
	told []nodes.MovementAspect
	on   []bool
}

func (w *aspectWorld) MovementAspect(a nodes.MovementAspect, on bool) {
	w.told = append(w.told, a)
	w.on = append(w.on, on)
}

// STUStatescriptStateMovementAspect_JumpDown and _JumpUp (children of STUStatescriptStateMovementAspect, one own field m_maxJumpHeight: the
// Trooper's 0x11E3 n31 drops 10 m, the Assassin's 0x1172 n24 jumps 5 m; Uprising's units hold theirs in a body graph, 0x0D1D n110) are told
// to the world of the entity whose graph holds them, with their height, while they are on, whether that world takes an AI or not.
// Catches: an aspect filed only as a request with a controller's AI (a body's never reached the walk) or JumpUp not modelled at all.
func TestAMovementAspectTellsItsWorldItsHeightWhileOn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		class  string
		height float64
	}{{nodes.JumpDownClass, 10}, {nodes.JumpUpClass, 5}} {
		if reg := nodes.New(); !reg.Models(c.class) || reg.Stub(c.class) {
			t.Fatalf("the registry does not model %s (or flags it a stub)", c.class)
		}
		w := &aspectWorld{}
		_, inst := rigOn(t, w, []int{0}, node(0, 0, c.class, `, "m_maxJumpHeight": `+floatVar(c.height)))
		inst.State(0).Begin(0)
		if len(w.told) != 1 || !w.on[0] || w.told[0].Class != c.class || w.told[0].Height != c.height {
			t.Fatalf("%s: the world was told %+v (%v)", c.class, w.told, w.on)
		}
		inst.State(0).End(false)
		if len(w.told) != 2 || w.on[1] || w.told[1].Key != w.told[0].Key {
			t.Errorf("%s: its end told %+v (%v)", c.class, w.told, w.on)
		}
	}
}
