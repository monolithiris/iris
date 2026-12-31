// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// throttleUnit is GetThrottle: x = right, y = forward (W is +y).
func throttleUnit() float64 { return expr.F32(1.0 / 127) }

// ViewVector is the unit vector a command looks along (s16 angle units; forward is (sin yaw, 0, cos yaw), the pitch is
// positive looking down), as the client's builds it: the pitch's (0, sinf(-p), cosf(-p)) turned by the body's
// rotation quaternion of the yaw (viewTurn, clientQuat), to the bit.
func ViewVector(yaw, pitch int) expr.Vec3 {
	v := viewTurn(clientQuat(int16(yaw), 0, 0), int16(pitch))
	return expr.Vec3{X: float64(v[0]), Y: float64(v[1]), Z: float64(v[2])}
}

// editBits are the command button bits and the logical button each makes an edge of, in the client's order
var edgeBits = [...][2]int{
	{0x40, 11}, {0x80, 12}, {0x01, 20}, {0x02, 29}, {0x08, 35}, {0x10, 36}, {0x20, 37}, {0x04, 30},
	{0x800, 31}, {0x400, 14}, {0x01, 111}, {0x02, 112}, {0x04, 113}, {0x08, 114}, {0x10, 110}, {0x20, 116},
	{0x40, 115},
}

// ButtonBit is the command button bit that makes an edge of the logical button (edgeBits, the client's order: the first bit
// that names it); false for a logical button no bit presses (an action byte's, actionButton).
func ButtonBit(logical int) (int, bool) {
	for _, e := range edgeBits {
		if e[1] == logical {
			return e[0], true
		}
	}
	return 0, false
}

// actionLogical is the client's table of the logical button each action byte presses (46 {action, logical} pairs
// read by; entry 0 is {0, -1}, no button): the weapon slots and the wheel 1-19, the communication wheel 20-38, and the
// rest, among them action 42 = logical 81 (H: the hero select key, which the Practice Range computer 0x265F n35 listens for in
// the player's per-target child) and 43 = logical 90 (the Practice Range graphs 0x2931 / 0xBD6).
var actionLogical = [...]int{
	-1, 15, 16, 17, 18, 19, 21, 22, 56, 71, 91, 92, 93, 94, 95, 96, 120, 97, 98, 99,
	100, 101, 102, 103, 104, 105, 106, 107, 108, 133, 134, 135, 136, 137, 138, 139, 140, 141, 142, 117,
	118, 109, 81, 90, 2, 3,
}

// actionButton is the logical button an action byte presses and releases.
func actionButton(action int) (int, bool) {
	if action <= 0 || action >= len(actionLogical) {
		return 0, false
	}
	return actionLogical[action], true
}

// ButtonAction is the action byte that emits a logical button not represented
// by a held command bit. The table is the same one used to decode commands.
func ButtonAction(logical int) (int, bool) {
	for action := 1; action < len(actionLogical); action++ {
		if actionLogical[action] == logical {
			return action, true
		}
	}
	return 0, false
}

// ButtonEdges are the logical-button edges of one command: one per changed bit, pressed = the bit is
// now set; an action byte presses and releases its button.
func ButtonEdges(previous, buttons, action int) []runtime.Edge {
	var edges []runtime.Edge
	for _, e := range edgeBits {
		if (previous^buttons)&e[0] != 0 {
			edges = append(edges, runtime.Edge{Button: e[1], Pressed: buttons&e[0] != 0})
		}
	}
	if button, ok := actionButton(action); ok {
		edges = append(edges, runtime.Edge{Button: button, Pressed: true}, runtime.Edge{Button: button, Pressed: false})
	}
	return edges
}

// The move keys, logical buttons 7 FORWARD, 8 BACK, 9 LEFT and 10 RIGHT (the names table), which an AI's press-button states
// name (the unstick behaviour 0x0C83 n4, n7..n13). No command bit and no action byte presses them (edgeBits, actionLogical): a
// player's move keys reach the server as the command's throttle bytes. INFERRED: an AI's press of one is full throttle that
// way, a press of two (0x0C83 State 9..12: forward or back with left or right) both.
const (
	logicalForward = 7
	logicalBack    = 8
	logicalLeft    = 9
	logicalRight   = 10
)

// MoveKeysThrottle is the throttle (forward, right), -127..127, of the move keys among pressed logical buttons; false when
// none is a move key.
func MoveKeysThrottle(buttons []int) (forward, right int, ok bool) {
	for _, b := range buttons {
		switch b {
		case logicalForward:
			forward, ok = 127, true
		case logicalBack:
			forward, ok = -127, true
		case logicalLeft:
			right, ok = -127, true
		case logicalRight:
			right, ok = 127, true
		}
	}
	return forward, right, ok
}
