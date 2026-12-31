// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server/servertest"
)

// A map object with the movement component is created with its movement state (world.CreatePlaceableMoving), so the client's
// component, and the physics body it builds at the create, start at the object's scale: Hanamura's door 856 (def 0x292C, MVST, map
// scale 0.72) decodes as a placeable create with a movement block at 0.72 and the map's place; spawn wall 365 (def 0x1C90, MST, no
// movement component) keeps the plain create. Catches: the plain create for 856, which left the client's body at the base state's
// 1.0 (s168 run 20261109-133547: the stock client stood on the door's mesh top at scale 1.0 in all 416 grounded rows).
func TestAMovementPlaceablesCreateCarriesItsScale(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapHanamura, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Skip("no Hanamura in the map list")
	}
	a := newBenchWith(t, game, nil)
	a.run(1)
	door, okDoor := a.m.byID[0x80000000|856]
	wall, okWall := a.m.byID[0x80000000|365]
	if !okDoor || !okWall {
		t.Fatalf("Hanamura's door 856 (%v) or wall 365 (%v) is not a running object", okDoor, okWall)
	}
	read := func(placeable int) *servertest.Create {
		o := a.m.byID[0x80000000|uint32(placeable)]
		record, err := a.m.objectCreate(0, uint32(placeable), o)
		if err != nil {
			t.Fatal(err)
		}
		data, err := record.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		c, err := servertest.ReadCreate(data)
		if err != nil {
			t.Fatalf("placeable %d's create does not read: %v", placeable, err)
		}
		if !c.Placeable || c.Index != uint32(placeable) {
			t.Fatalf("placeable %d's create reads as %+v", placeable, c)
		}
		return c
	}
	c := read(856)
	if c.Movement == nil {
		t.Fatal("door 856's create carries no movement block")
	}
	if math.Abs(c.Movement.Scale-0.72) > 1.0/1024 {
		t.Errorf("door 856's create state is at scale %v, want the map's 0.72", c.Movement.Scale)
	}
	for k := range door.Position {
		if math.Abs(c.Movement.Position[k]-door.Position[k]) > 1.0/1024 {
			t.Errorf("door 856's create state stands at %v, want the map's %v", c.Movement.Position, door.Position)
			break
		}
	}
	if w := read(365); w.Movement != nil {
		t.Errorf("wall 365 (%v, no movement component) was created with a movement block", wall.Definition)
	}
}
