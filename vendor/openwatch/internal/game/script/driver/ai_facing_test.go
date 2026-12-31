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

const defaultFacingClass = "STUStatescriptStateDefaultAIFacing"

// The default facing record as written to the pawn's component 86. With no state on, the component's own default is
// (5.0, false). With both fields unset, begin writes 0.1 and false; a rate
// below 0.1 is held to it and one above kept; the Detonator's 0x0DA4 n19,
// 20 and true, is 20 and true. The begin runs again for a changed config (slot 25 is the same function) and the end puts the
// component's own back whatever was on: no stack.
func TestTheDefaultFacingIsTheClientsRecord(t *testing.T) {
	engine := driver.NewAIEngine(scripttest.Names().AI())
	if f := engine.Facing(); f != (driver.Facing{ChaseRate: 5}) {
		t.Fatalf("with no state on the record is %+v, want the component's 5 and false", f)
	}
	state := func(key int, fields map[string]expr.Value) nodes.AIState {
		return nodes.AIState{Class: defaultFacingClass, Key: [3]int{key}, Fields: fields}
	}
	engine.Request(state(1, map[string]expr.Value{}), true)
	if f := engine.Facing(); f != (driver.Facing{ChaseRate: 0.1}) {
		t.Fatalf("an unset state writes %+v, want 0.1 and false", f)
	}
	engine.Request(state(1, map[string]expr.Value{"chaseRate": 0.05}), true)
	if f := engine.Facing(); f.ChaseRate != 0.1 {
		t.Fatalf("a rate of 0.05 is written as %v, want 0.1 (clamped to minimum 0.1)", f.ChaseRate)
	}
	engine.Request(state(2, map[string]expr.Value{"chaseRate": 20.0, "faceDesiredVelocity": true}), true)
	if rate, faces := engine.WalkFacingRate(); rate != 20 || !faces {
		t.Fatalf("the Detonator's 0x0DA4 n19 faces its velocity %v at %v, want true at 20", faces, rate)
	}
	engine.Request(state(1, nil), false)
	if f := engine.Facing(); f != (driver.Facing{ChaseRate: 5}) {
		t.Fatalf("after an end the record is %+v, want the component's own 5 and false", f)
	}
}
