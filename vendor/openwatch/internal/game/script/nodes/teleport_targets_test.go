// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

type teleportTargetsWorld struct {
	runtime.BaseWorld
	moved map[uint32]expr.Vec3
}

func (w *teleportTargetsWorld) Teleport(entity uint32, to expr.Vec3) bool {
	w.moved[entity] = to
	return true
}

func (*teleportTargetsWorld) Stands(uint32) (expr.Vec3, bool) {
	return expr.Vec3{X: 10, Y: 2, Z: 3}, true
}

// Original Archives 14D4 passes its tracked outside-player list to TeleportTo.
// Every valid member must move; an empty list must never move the owner.
func TestATeleportMovesEveryExplicitTargetWithoutMovingItsOwner(t *testing.T) {
	w := &teleportTargetsWorld{moved: map[uint32]expr.Vec3{}}
	fields := `, "m_target":{"$":"STUConfigVarDynamic","m_identifier":7401,"m_global":0}, "m_locationWS":{"$":"STUConfigVarVec3","m_value":{"$":"teVec3","X":10,"Y":2,"Z":3}}`
	entryThen(t, w, actionNode(1, "STUStatescriptActionTeleportTo", fields), []runtime.VarValue{{ID: 7401, Value: expr.Array{
		expr.Entity{ID: 7}, expr.Entity{ID: 8}, expr.Entity{ID: 7}, expr.Entity{},
	}}})
	if len(w.moved) != 2 || w.moved[7] != (expr.Vec3{X: 10, Y: 2, Z: 3}) || w.moved[8] != w.moved[7] {
		t.Fatalf("teleported targets = %v, want exactly 7 and 8 at the destination", w.moved)
	}
	w.moved = map[uint32]expr.Vec3{}
	entryThen(t, w, actionNode(1, "STUStatescriptActionTeleportTo", fields), []runtime.VarValue{{ID: 7401, Value: expr.Array{}}})
	if len(w.moved) != 0 {
		t.Fatal("an empty explicit target list moved the owner")
	}
}
