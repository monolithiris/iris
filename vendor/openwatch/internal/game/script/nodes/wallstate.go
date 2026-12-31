// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// WallOutputs are the output fields of STUStatescriptStateWallMove (node +0x170, +0x178 and +0x180): the wall's normal, the side
// the wall is on and the climb's status.
var WallOutputs = [3]string{stuname.M_out_SurfaceNormal, stuname.M_out_WallSide, stuname.M_out_Status}

// wallState gives a graph what the wall climb of its entity is doing. The controller itself is the mover's
// (mover.ClimbStateClass); the state only reads it. The client does so at every frame of the state (0xd29a50, slot +0x70 of the
// vtable 0x2631bc0, called by 0x9b0750), from the block its movement state has while the flag 0x80 is set: the status byte
// +0x1C and the side byte +0x1D.
type wallState struct{ runtime.Base }

func (w *wallState) OnEnter() {
	w.Ticks()
	w.update()
}

func (w *wallState) Tick() { w.update() }

func (w *wallState) update() {
	m, ok := movementOf(w.State)
	if !ok {
		return
	}
	normal, side, status := expr.Vec3{Y: 1}, 0, 1 // with no climb hung
	if m.ClimbHung {
		normal = expr.Vec3{X: m.ClimbNormal[0], Y: m.ClimbNormal[1], Z: m.ClimbNormal[2]}
		side, status = m.ClimbSide, m.Climb
	}
	keepOutput(w.State, WallOutputs[0], normal, expr.Vec3{Y: 1}, sameVector)
	keepOutput(w.State, WallOutputs[1], side, 0, sameInt)
	keepOutput(w.State, WallOutputs[2], status, 0, sameInt) // a missing status is no 1: the 1 of no wall is written
}

// movementOf is the movement of the state's entity; false in a world that does not know it.
func movementOf(s *runtime.State) (Movement, bool) {
	world, ok := s.Inst.Comp.World.(MovementWorld)
	if !ok {
		return Movement{}, false
	}
	return world.MovementOf(s.Inst.Comp.Entity)
}

// keepOutput writes an output of the state when its variable reads another value. It asks the variable, not the last write, so
// that a write a correction undid is made again at the next tick. A variable that does not exist counts as holding none, and is
// not made only to hold that.
func keepOutput(s *runtime.State, field string, value, none expr.Value, same func(a, b expr.Value) bool) {
	target, ok := expr.Lvalue(s.Field(field))
	if !ok {
		return
	}
	now := none
	if v := s.Inst.FindVar(target.Scope, target.ID, false); v != nil {
		now = v.Value()
	}
	if !same(now, value) {
		s.Inst.Write(target, true, value)
	}
}

func sameVector(a, b expr.Value) bool { return a == b }
func sameInt(a, b expr.Value) bool    { return expr.Int(a) == expr.Int(b) }
func sameFloat(a, b expr.Value) bool  { return expr.Float(a) == expr.Float(b) }
