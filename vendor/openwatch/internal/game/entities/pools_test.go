// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"bytes"
	"math"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// A pet's create carries its master's team bit when the host gives one; an entity whose definition has no pet component
// gets neither the team bit nor the master, as a component its entity lacks fails the client's whole frame.
// Catches: a component in a create that its entity does not have, on which the real client crashes (live test 2026-10-15). Rule 2:
// the client's component table says which it has. Rule 3: the E2E run looks at a datagram's size and keys, never at this.
func TestTheCreateCarriesTheMastersTeamBitWhenTheHostGivesOne(t *testing.T) {
	b := newBench(t, entities.Config{})
	b.host.team = 0x800000
	at := nodes.Making{Maker: body, Position: expr.Vec3{X: 1, Y: 2, Z: 3}, Facing: expr.Vec3{X: 1}, HasFacing: true}
	o := world.DefaultCreate()
	o.FrameBack = entities.CreateFrameBack(b.set.Frame()) // the state at the set's frame (Entity.Create)
	o.Position = [3]float32{1, 2, 3}
	o.Rotation = [4]float32{0, float32(0.7071067811865476), 0, float32(0.7071067811865476)}
	o.Movement = &world.Movement{Position: [3]float64{1, 2, 3}, Yaw: 16384} // the place in a movement block too (Entity.Create)
	team := world.Component{Index: 26, Values: []any{uint64(0x800000)}}
	ffa := world.Component{Index: 26, Values: []any{uint64(0x8000000)}} // team 4, a free-for-all's
	for _, c := range []struct {
		word       uint64
		def        uint64
		components world.Components
	}{
		{0x800000, petDef, world.Components{team, {Index: 72, Values: []any{player}}}},
		{0x800000, plainDef, nil},
		// in a free-for-all also the master's group
		{0x8000000, petDef, world.Components{ffa, {Index: 72, Values: []any{player}}, {Index: world.GroupComponent, Values: []any{player}}}},
	} {
		b.host.team = c.word
		at.Definition = c.def
		id, _ := b.set.MakeEntity(at)
		got, err := b.set.Get(id).Create(3)
		if err != nil {
			t.Fatal(err)
		}
		want, err := world.Create(3, c.def, c.components, o)
		if err != nil {
			t.Fatal(err)
		}
		gotBytes, _ := got.Bytes()
		wantBytes, _ := want.Bytes()
		if !bytes.Equal(gotBytes, wantBytes) {
			t.Errorf("%04X: create %x, want %x", c.def&0xFFFF, gotBytes, wantBytes)
		}
	}
	alone := entities.New(entities.Config{Names: scripttest.Names(), Graphs: b.store, Host: b.host}, 0)
	id, _ := alone.MakeEntity(nodes.Making{Maker: 0xA0000999, Definition: petDef})
	got, _ := alone.Get(id).Create(0)
	plain := world.DefaultCreate()
	plain.FrameBack = entities.CreateFrameBack(alone.Frame())
	plain.Movement = &world.Movement{}
	want, _ := world.Create(0, petDef, world.Components{{Index: 72, Values: []any{uint32(0xA0000999)}}}, plain)
	gotBytes, _ := got.Bytes()
	wantBytes, _ := want.Bytes()
	if !bytes.Equal(gotBytes, wantBytes) {
		t.Errorf("a pet of no player's: create %x, want %x (its maker as master, no team bit)", gotBytes, wantBytes)
	}
}

// An entity made on a wall stands on it: its rotation turns its up axis onto the wall's normal and its forward onto the way it
// was thrown, flattened onto the wall, and its create's movement block carries that tilt, where every made entity stood upright.
func TestAnEntityMadeOnAWallStandsOnIt(t *testing.T) {
	t.Parallel()
	b := newBench(t, entities.Config{})
	at := nodes.Making{Maker: body, Definition: plainDef, Position: expr.Vec3{X: 1, Y: 2, Z: 3}, Facing: expr.Vec3{Z: 1}, HasFacing: true,
		Up: expr.Vec3{Z: -2}, HasUp: true} // a wall facing back along the throw
	id, _ := b.set.MakeEntity(at)
	e := b.set.Get(id)
	q := e.Rotation()
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	up := [3]float64{2 * (x*y - z*w), 1 - 2*(x*x+z*z), 2 * (y*z + x*w)} // the rotation's y column
	if math.Abs(up[0]) > 1e-6 || math.Abs(up[1]) > 1e-6 || math.Abs(up[2]+1) > 1e-6 {
		t.Fatalf("the entity's up axis is %v, want the wall's normal (0, 0, -1)", up)
	}
	record, err := e.Create(0)
	if err != nil {
		t.Fatal(err)
	}
	o := world.DefaultCreate()
	o.FrameBack = entities.CreateFrameBack(b.set.Frame())
	o.Position, o.Rotation = [3]float32{1, 2, 3}, q
	yaw, tilt, roll := world.EulerUnits([4]float64{x, y, z, w})
	if tilt == 0 && roll == 0 {
		t.Fatalf("a wall's entity stands upright (yaw %d)", yaw)
	}
	o.Movement = &world.Movement{Position: [3]float64{1, 2, 3}, Yaw: yaw, Tilt: tilt, Roll: roll}
	want, _ := world.Create(0, plainDef, nil, o)
	gotBytes, _ := record.Bytes()
	wantBytes, _ := want.Bytes()
	if !bytes.Equal(gotBytes, wantBytes) {
		t.Errorf("the create %x, want %x (the place and the tilt in its movement block)", gotBytes, wantBytes)
	}
}

// A made body's create carries every pool its HealthPool states hold, armour too (the made route's units of the data hold
// health and shields: match's TestAMadeUnitsPoolsReachItsClientAtTheCreateAndAfterAHit): component 51 with each kind's base
// pool in its slot 0, numbered shields, armour, health as combat's updates number them (combat.Vitals.number), so the first
// hit's update of one part goes on from the create's numbers. pooledDef's 0033 overrides give 250 health and 50 armour.
func TestAMadeEntitysCreateCarriesItsArmourAndHealth(t *testing.T) {
	t.Parallel()
	b := newBench(t, entities.Config{})
	id, ok := b.set.MakeEntity(nodes.Making{Maker: body, Definition: pooledDef, Position: expr.Vec3{X: 1}})
	if !ok {
		t.Fatal("no entity")
	}
	b.set.Step(1)
	record, err := b.set.Get(id).Create(0)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := record.Bytes()
	got, err := servertest.ReadCreate(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int][]byte{
		world.ArmourPool * world.PoolsPerKind: world.Pool(1, world.ArmourPool, 50, 50),
		world.HealthPool * world.PoolsPerKind: world.Pool(2, world.HealthPool, 250, 250),
	}
	parts := got.Components[51]
	if len(parts) != len(want) {
		t.Fatalf("the create's component 51 sets fields %v, want the armour's and the health's", parts)
	}
	for k, part := range want {
		if sent, _ := parts[k].([]byte); !bytes.Equal(sent, part) {
			t.Errorf("the create's part %d is %x, want %x", k, sent, part)
		}
	}
}
