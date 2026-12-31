// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package clientview

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

func record(r *world.Record, err error) []byte {
	if err != nil {
		panic(err)
	}
	raw, _ := r.Bytes()
	return raw
}

// A create's head reads back as the client reads it: the definition's index in each of its three widths, the flags and the
// transform; a placeable's index; and a destroy takes the entity away.
func TestTheClientReadsACreatesHeadAndADestroy(t *testing.T) {
	t.Parallel()
	c := New(nil)
	for _, definition := range []uint64{guidname.EntityGenji, 0x040000000001403E, 0x0400000123456789} {
		o := world.DefaultCreate()
		o.Position = [3]float32{1.5, -2, 30.25}
		o.SkinTheme = 7
		raw := record(world.Create(0, definition, nil, o))
		e := &Entity{}
		if err := e.readCreate(raw); err != nil {
			t.Fatal(err)
		}
		if e.Definition != uint32(definition) || e.Position != [3]float64{1.5, -2, 30.25} || e.Flags&world.WithTransform == 0 {
			t.Errorf("definition %X read as %X at %v, flags %X", definition, e.Definition, e.Position, e.Flags)
		}
	}
	raw := record(world.CreatePlaceable(0, 818))
	u := &world.EntityUpdate{Entity: 0x80000332, Op: world.OpCreate}
	if err := c.Take(Sent{Tick: 0, Update: u, Record: raw}); err != nil {
		t.Fatal(err)
	}
	if !c.Exists(u.Entity) || c.Entity(u.Entity).Placeable != 818 {
		t.Errorf("the placeable's create gave %+v", c.Entity(u.Entity))
	}
	if err := c.Take(Sent{Tick: 1, Update: &world.EntityUpdate{Entity: u.Entity, Op: world.OpDestroy}}); err != nil {
		t.Fatal(err)
	}
	if c.Exists(u.Entity) {
		t.Error("the entity is there after its destroy")
	}
}

// An update of component 51 reads back as the client's health bar: the parts it sets, the others kept from before, at any
// origin of the payload (the component pads to its bytes).
func TestTheClientReadsAHealthUpdatesParts(t *testing.T) {
	t.Parallel()
	for _, origin := range []int{0, 3, 13} {
		c := New(nil)
		take := func(tick int, component world.Component) {
			t.Helper()
			raw := record(world.Update(origin, world.Components{component}))
			if err := c.Take(Sent{Tick: tick, Update: &world.EntityUpdate{Entity: 7, Op: world.OpUpdate}, Record: raw, Origin: origin}); err != nil {
				t.Fatal(err)
			}
		}
		take(0, world.Health(600, 600, 0, 0))
		if now, most, known := c.Health(7); !known || now != 600 || most != 600 {
			t.Errorf("origin %d: full health read as %v of %v (%v)", origin, now, most, known)
		}
		parts := make([]any, 3*world.PoolsPerKind)
		parts[world.ArmourPool*world.PoolsPerKind] = world.Pool(2, world.ArmourPool, 100, 40)
		take(1, world.Component{Index: 51, Values: parts})
		if now, most, _ := c.Health(7); now != 640 || most != 700 {
			t.Errorf("origin %d: health and armour read as %v of %v, want 640 of 700", origin, now, most)
		}
	}
}

// A create's component 51 is the client's health bar before any update (the create reader reads its components with the update's
// reader): a body made with health, armour and shields shows them all, and an update of one part keeps the others.
func TestTheClientReadsACreatesHealthParts(t *testing.T) {
	t.Parallel()
	c := New(nil)
	raw := record(world.CreatePlaceableMoving(0, 818, world.Components{{Index: 26, Values: []any{uint64(1)}}, world.Health(250, 250, 50, 100)},
		&world.Movement{Position: [3]float64{1, 2, 3}}, world.CreateFrameBack(100)))
	if err := c.Take(Sent{Update: &world.EntityUpdate{Entity: 7, Op: world.OpCreate}, Record: raw}); err != nil {
		t.Fatal(err)
	}
	if now, most, known := c.Health(7); !known || now != 400 || most != 400 {
		t.Fatalf("the create's pools read as %v of %v (known %v), want 400 of 400", now, most, known)
	}
	parts := make([]any, 3*world.PoolsPerKind)
	parts[world.ShieldsPool*world.PoolsPerKind] = world.Pool(1, world.ShieldsPool, 100, 90)
	if err := c.Take(Sent{Tick: 1, Update: &world.EntityUpdate{Entity: 7, Op: world.OpUpdate}, Record: record(world.Update(0, world.Components{{Index: 51, Values: parts}}))}); err != nil {
		t.Fatal(err)
	}
	if now, most, _ := c.Health(7); now != 390 || most != 400 {
		t.Errorf("after a hit on the shields the bar reads %v of %v, want 390 of 400", now, most)
	}
}
