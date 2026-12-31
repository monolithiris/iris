// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: an AI pawn that holds its target and never fires: OR14's 0xDEE and Bastion's 0xDF0 press their fire and ability buttons
// with STUStatescriptStateAIPressButton, whose request no engine read, so pawnEdges only ever pressed the fire control.
func TestAPressButtonStateHoldsOrTapsItsButtonOnThePawn(t *testing.T) {
	names := scripttest.Names()
	ai := names.AI()
	const button, tapped = 35, 36
	press := func(key int, button int, single float64) nodes.AIState {
		return nodes.AIState{Kind: ai.Button, Entity: 7, Key: [3]int{1, key, 1}, Fields: map[string]expr.Value{
			ai.ButtonInput: button, ai.ButtonEntity: expr.Entity{ID: 3}, ai.ButtonSingle: single,
		}}
	}
	c := &Entity{ID: 7, Pawn: 3, ai: driver.NewAIEngine(ai)}
	pawn := &Entity{ID: 3}
	s := &Set{cfg: Config{Names: names}, list: []*Entity{c, pawn}, byID: map[uint32]*Entity{3: pawn, 7: c}}
	frame := func() []runtime.Edge { return s.pawnEdges(pawn) }

	c.ai.Request(press(1, button, 0), true)
	c.ai.Request(press(2, tapped, 1), true)
	if got := frame(); len(got) != 2 || got[0] != (runtime.Edge{Button: button, Pressed: true}) || got[1] != (runtime.Edge{Button: tapped, Pressed: true}) {
		t.Fatalf("the states' first frame: %v, want both buttons pressed", got)
	}
	if got := frame(); len(got) != 1 || got[0] != (runtime.Edge{Button: tapped}) {
		t.Fatalf("the second frame: %v, want the single press released and the held one kept", got)
	}
	c.ai.Request(press(1, button, 0), false)
	if got := frame(); len(got) != 1 || got[0] != (runtime.Edge{Button: button}) {
		t.Fatalf("the held state's end: %v, want its button released", got)
	}
}
