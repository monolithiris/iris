// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

// Catches: the way search not given the path constraints that are on, or given the destination's. The OR14's 0x06FE n14
// (STUStatescriptStatePathConstraint_DistanceFromTarget: m_targetPos GetAITarget, m_radius the distance to it, m_height 2, m_maxExtraCost 30,
// m_usage 0 PATHFIND) is the way's; one of m_usage 1 (POINTFIND) is not.
func TestThePathConstraintsOnAreTheWaysOwn(t *testing.T) {
	engine := driver.NewAIEngine(scripttest.Names().AI())
	target := expr.Entity{ID: 12}
	for i, usage := range []float64{0, 1} {
		engine.Request(nodes.AIState{Class: driver.PathConstraintClass, Key: [3]int{1, i, 1}, Fields: map[string]expr.Value{
			"targetPos": target, "radius": 24.0, "height": 2.0, "maxExtraCost": 30.0, "usage": usage,
		}}, true)
	}
	got := engine.PathConstraints()
	want := driver.PathConstraint{Center: target, Radius: 24, Height: 2, MaxExtra: 30}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("the way's constraints %+v, want [%+v]", got, want)
	}
}

// Catches: the leaps of a walker read from the wrong aspect: the latest of a class decides within a list (the Sniper's 0x1138 n32 switch
// holds n30, 30 m, or n33, 1 m), the first list that holds a class decides over the next (a controller's graphs before its pawn's), and a
// class none holds gives 0.
func TestTheLeapsAreTheLatestAspectOfTheFirstListThatHoldsOne(t *testing.T) {
	var controller, pawn driver.Aspects
	pawn.File(nodes.MovementAspect{Class: nodes.JumpDownClass, Key: [3]int{2, 110, 1}, Height: 3}, true)
	if down, up := driver.Leaps(&controller, &pawn); down != 3 || up != 0 {
		t.Fatalf("the pawn's alone: %v %v, want 3 0", down, up)
	}
	controller.File(nodes.MovementAspect{Class: nodes.JumpDownClass, Key: [3]int{1, 30, 1}, Height: 30}, true)
	controller.File(nodes.MovementAspect{Class: nodes.JumpDownClass, Key: [3]int{1, 33, 1}, Height: 1}, true)
	controller.File(nodes.MovementAspect{Class: nodes.JumpUpClass, Key: [3]int{1, 31, 1}, Height: 1}, true)
	if down, up := driver.Leaps(&controller, &pawn); down != 1 || up != 1 {
		t.Fatalf("the controller's latest: %v %v, want 1 1", down, up)
	}
	controller.File(nodes.MovementAspect{Class: nodes.JumpDownClass, Key: [3]int{1, 33, 1}, Height: 1}, false)
	if down, _ := driver.Leaps(&controller, &pawn); down != 30 {
		t.Errorf("once the latest ends: %v, want 30", down)
	}
}
