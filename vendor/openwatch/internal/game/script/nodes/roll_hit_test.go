// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// rollWorld is a world whose body's movement reports a roll hit in the frames listed (with Other as given).
type rollWorld struct {
	runtime.BaseWorld
	hit   map[int]bool
	other bool
	frame *int
}

func (w *rollWorld) MovementOf(entity uint32) (nodes.Movement, bool) {
	if entity != victim {
		return nodes.Movement{}, false
	}
	return nodes.Movement{RollHit: w.hit[*w.frame], RollHitOther: w.other}, true
}

// The roll's update follows m_onBounce (+0x120) in the frame whose move recorded a hit
// , m_onCharacterBounce (+0x128) instead when the hit met another character (block
// +0x19). Wrecking Ball's 0x1203 n174 leads m_onBounce to the impact Wait n94 (state 58), its vibration and STUStatescriptStateClientOnlyController: the
// client began them at its bounce (live key key-01ca-901 C 1970 +57 +58 +82 +101), the server never did.
// Catches: the roll state following neither plug.
func TestTheRollFollowsItsHitPlugInTheFrameOfTheHit(t *testing.T) {
	t.Parallel()
	for _, other := range []bool{false, true} {
		frame := 0
		w := &rollWorld{hit: map[int]bool{2: true}, other: other, frame: &frame}
		roll := node(1, 0, mover.RollStateClass, `, "m_onBounce": `+plug(2)+`, "m_onCharacterBounce": `+plug(3))
		wall := node(2, 1, "STUStatescriptStateWait", `, "m_timeout": `+floatVar(5))
		body := node(3, 2, "STUStatescriptStateWait", `, "m_timeout": `+floatVar(5))
		entry := node(0, -1, "STUStatescriptEntry", `, "m_outPlug": `+plug(1))
		c, inst := componentOf(t, victim, w, storeOf(t, graphJSON(1, []int{1, 2, 3}, []int{0}, entry, roll, wall, body)), nil)
		for frame = 0; frame < 2; frame++ {
			c.RunFrame(frame, nil)
		}
		if !inst.State(0).Active || inst.State(1).Active || inst.State(2).Active {
			t.Fatalf("other %v, before the hit: roll %v wall %v body %v, want the roll alone", other, inst.State(0).Active,
				inst.State(1).Active, inst.State(2).Active)
		}
		c.RunFrame(frame, nil)
		if inst.State(1).Active == other || inst.State(2).Active != other {
			t.Fatalf("other %v, the hit's frame: wall %v body %v", other, inst.State(1).Active, inst.State(2).Active)
		}
	}
}
