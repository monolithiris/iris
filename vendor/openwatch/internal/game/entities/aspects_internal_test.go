// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: a made pawn's way not given the movement aspects of the data (a body's graphs run in its body script's world, a controller's in
// the made entity's): Uprising's units hold theirs in a body graph (0x0D1D n110, begun by
// its entry n4: JumpDown 3 m) and the Trooper in a controller graph (0x11E3 n31: JumpDown 10 m), so the walk reads the controller's and then
// the pawn's own (Set.MovementAspects, driver.Leaps): the body alone drops 3 m, under a controller holding 10 m it drops 10 m.
func TestAMadePawnsWalkReadsItsOwnAndItsControllersAspects(t *testing.T) {
	store := scripttest.Graphs(t)
	names := scripttest.Names()
	pawn := &Entity{ID: 3, script: &driver.BodyScript{World: &driver.BodyWorld{}}}
	c := &Entity{ID: 7, Pawn: 3}
	set := &Set{list: []*Entity{c, pawn}, byID: map[uint32]*Entity{3: pawn, 7: c}}
	set.cfg = Config{Names: names}
	run := func(e *Entity, id int) {
		t.Helper()
		var world runtime.World = &entityWorld{set: set, entity: e}
		if e.script != nil {
			world = e.script.World // a body's graphs run in its body script's world
		}
		comp := runtime.NewComponent(runtime.Config{Names: names, Entity: e.ID, World: world, Registry: nodes.New(), Graphs: store})
		g := store.Graph(id)
		if g == nil {
			t.Fatalf("graph %#x is not in the store", id)
		}
		if _, err := comp.Create(g, runtime.NoID, nil, -1, nil, true); err != nil {
			t.Fatal(err)
		}
		comp.RunFrame(1, nil)
	}
	run(pawn, 0x0D1D)
	if down, up := driver.Leaps(set.MovementAspects(3)...); down != 3 || up != 0 {
		t.Fatalf("the body alone: down %v up %v, want 3 and 0", down, up)
	}
	run(c, 0x11E3)
	if down, up := driver.Leaps(set.MovementAspects(3)...); down != 10 || up != 0 {
		t.Errorf("under the Trooper's controller graph: down %v up %v, want 10 and 0", down, up)
	}
}
