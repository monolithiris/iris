// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// Catches: damage the combat did between two script frames that the entity's graphs read a frame late: the entity's health
// variable (#253) must hold the host's health when the frame's conditions run, and its maximum (#1762) the pools'.
func TestCombatHealthReachesTheEntityScriptBeforeItsNextFrame(t *testing.T) {
	b := newBench(t, entities.Config{})
	id, _ := b.set.MakeEntity(nodes.Making{Maker: body, Definition: petDef})
	e := b.set.Get(id)
	e.Component().Launch(runtime.Launch{Graph: b.store.Graph(12), Policy: runtime.LaunchAnother, Schema: []runtime.VarValue{
		{Scope: expr.InstanceScope, ID: 587, Value: 1600.0}, {Scope: expr.InstanceScope, ID: 586, Value: 900.0},
	}})
	b.set.Step(1)
	b.host.health[e.ID] = [3]float64{200, 0, 0} // the combat's damage, between the frames
	b.set.Step(2)
	read := func(number int) expr.Value {
		if v := e.Component().EntityVar(number, false); v != nil {
			return v.Value()
		}
		return nil
	}
	if got := read(253); !expr.Same(got, 200.0) {
		t.Fatalf("the health variable stayed at %v, want 200", got)
	}
	if got := read(1762); !expr.Same(got, 1600.0) {
		t.Fatalf("the maximum-health variable is %v, want 1600", got)
	}
}
