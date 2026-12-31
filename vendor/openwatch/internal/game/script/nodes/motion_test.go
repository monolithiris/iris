// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// dashWorld keeps the dashes its body's graphs ask of the mover.
type dashWorld struct {
	runtime.BaseWorld
	dashes []nodes.Blink
}

func (w *dashWorld) Dash(b nodes.Blink) bool { w.dashes = append(w.dashes, b); return true }
func (w *dashWorld) Rewind(at expr.Vec3, length float64) bool {
	return false
}

// The dash action (STUStatescriptActionBlink) hands the mover the blink's configuration as the client's evaluator fills the
// controller: the nine floats in record order, m_throttleThreshold the input's dead zone (cfg +8), and the override point when it is a
// vector.
func TestTheDashActionHandsTheBlinksConfiguration(t *testing.T) {
	t.Parallel()
	w := &dashWorld{}
	entryThen(t, w, actionNode(1, stuname.STUStatescriptActionBlink, `, "m_distance": `+floatVar(7.5)+`, "m_pathingPreference": `+floatVar(0.7)+
		`, "m_throttleThreshold": `+floatVar(0.1)+`, "m_ground_MaxRise": `+floatVar(1)+`, "m_ground_MaxDrop": `+floatVar(1.5)+
		`, "m_air_MaxRise": `+intVar(1)+`, "m_air_MaxDrop": `+floatVar(2)+
		`, "m_overrideDstPos": {"$": "STUConfigVarVec3", "m_value": {"x": 1, "y": 2, "z": 3}}`), nil)
	if len(w.dashes) != 1 {
		t.Fatalf("dashes %+v, want one", w.dashes)
	}
	b := w.dashes[0]
	if b.Distance != 7.5 || b.Fallback != float64(float32(0.7)) || b.DeadZone != float64(float32(0.1)) || b.LiftGround != 1 ||
		b.DropGround != 1.5 || b.LiftAir != 1 || b.DropAir != 2 || b.Override == nil || *b.Override != [3]float64{1, 2, 3} {
		t.Fatalf("the blink %+v (override %v)", b, b.Override)
	}
}

// timedWorld is a world whose mover carries the body (MoverCarries) and whose movement holds flag 0x20 and the ledge block's
// status given for the frame run.
type timedWorld struct {
	runtime.BaseWorld
	status map[int]int
	frame  *int
}

func (w *timedWorld) MoverCarries() bool { return true }

func (w *timedWorld) MovementOf(entity uint32) (nodes.Movement, bool) {
	if entity != victim {
		return nodes.Movement{}, false
	}
	s, on := w.status[*w.frame]
	if !on {
		return nodes.Movement{}, true
	}
	return nodes.Movement{Flags: 0x20, LedgeStatus: s}, true
}

// The timed move's update finishes the state when the body's movement state has flag
// 0x20 and its ledge block (+0x110) at status 2 (the word +0x0E: the path done, or no path found), not when its time is out: a
// grapple's mantle onto a wall's ledge stays on while the controller follows its path. Catches (live wl0 run 20261115-101725,
// frames 2091, 3053, 4016, 5016, 6022, 6995, 8018: the client's record had flag 0x20 at the path's velocity after the server
// had ended the state and dropped the controller): the server ending it one update after its begin, or at its 0.2 s.
func TestTheTimedMoveEndsWhenItsControllersPathIsDone(t *testing.T) {
	t.Parallel()
	frame := 0
	w := &timedWorld{status: map[int]int{2: 1, 3: 1, 4: 1, 5: 1, 6: 1, 7: 1, 8: 1, 9: 1, 10: 1, 11: 1, 12: 1, 13: 1, 14: 1, 15: 1, 16: 1, 17: 2}, frame: &frame}
	timed := node(1, 0, "STUStatescriptStateVoxelClimb", `, "m_climbDestinationPos": {"$": "STUConfigVarVec3", "m_value": {"x": 1, "y": 2, "z": 3}}, "m_climbTime": `+floatVar(0.2))
	entry := node(0, -1, "STUStatescriptEntry", `, "m_outPlug": `+plug(1))
	c, inst := componentOf(t, victim, w, storeOf(t, graphJSON(1, []int{1}, []int{0}, entry, timed)), nil)
	for frame = 0; frame <= 16; frame++ {
		c.RunFrame(frame, nil)
		if !inst.State(0).Active {
			t.Fatalf("frame %d: the timed move ended while its controller's block is at status %d", frame, w.status[frame])
		}
	}
	c.RunFrame(frame, nil)
	if inst.State(0).Active {
		t.Fatalf("frame %d: the block is at status 2 and the timed move is still on", frame)
	}
}
