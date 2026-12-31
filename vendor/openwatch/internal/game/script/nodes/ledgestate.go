// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// LedgeOutputs are the output fields of STUStatescriptStateLedgeClimb (node +0x128, +0x130 and +0x138): the point of the edge
// that is grabbed, the yaw that faces the wall, and how high the edge is over the first point of the climb's path, never under 0.
var LedgeOutputs = [3]string{stuname.M_out_LedgePosition, stuname.M_out_LedgeYaw, stuname.M_out_LedgeStartHeight}

// ledgeState gives a graph the ledge its entity grabs. The controller is the mover's (mover.LedgeStateClass); the client reads its
// block at every frame of the state (0xd288e0), while the block's status is 1 (grabbing).
type ledgeState struct{ runtime.Base }

func (l *ledgeState) OnEnter() {
	l.Ticks()
	l.update()
}

func (l *ledgeState) Tick() { l.update() }

func (l *ledgeState) update() {
	m, ok := movementOf(l.State)
	if !ok {
		return
	}
	var edge expr.Vec3
	var yaw, height float64
	if m.Ledge {
		edge = expr.Vec3{X: m.LedgeEdge[0], Y: m.LedgeEdge[1], Z: m.LedgeEdge[2]}
		yaw, height = m.LedgeYaw, m.LedgeHeight
	}
	keepOutput(l.State, LedgeOutputs[0], edge, expr.Vec3{}, sameVector)
	keepOutput(l.State, LedgeOutputs[1], yaw, 0.0, sameFloat)
	keepOutput(l.State, LedgeOutputs[2], height, 0.0, sameFloat)
}
