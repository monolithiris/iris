// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"bytes"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

// A made entity the client builds without a movement component (component 28) is created with its transform alone, and one
// it builds with that component gets the movement block too.
// Catches: a create with a movement state for an entity without component 28, which the stock create reader fails
// with 0x40135 ("Missing movement component") and the client leaves the game (Moira's Fade, 2026-10-28 playtest).
func TestAMadeEntityWithoutAMoverIsCreatedWithItsTransformAlone(t *testing.T) {
	t.Parallel()
	b := newBench(t, entities.Config{})
	at := nodes.Making{Maker: body, Position: expr.Vec3{X: 1, Y: 2, Z: 3}, Facing: expr.Vec3{Z: 1}, HasFacing: true}
	for _, c := range []struct {
		def   uint64
		mover bool
	}{{noHealth, false}, {petDef, true}} {
		at.Definition = c.def
		id, _ := b.set.MakeEntity(at)
		got, err := b.set.Get(id).Create(0)
		if err != nil {
			t.Fatal(err)
		}
		gotBytes, _ := got.Bytes()
		o := world.DefaultCreate()
		o.Position = [3]float32{1, 2, 3}
		o.Rotation = b.set.Get(id).Rotation()
		without, _ := world.Create(0, c.def, nil, o)
		o.Movement = &world.Movement{Position: [3]float64{1, 2, 3}}
		o.FrameBack = entities.CreateFrameBack(b.set.Frame())
		with, _ := world.Create(0, c.def, nil, o)
		hasBlock := hasMovement(t, gotBytes, without, with)
		if hasBlock != c.mover {
			t.Errorf("%04X: movement block %v, want %v", c.def&0xFFFF, hasBlock, c.mover)
		}
	}
}

// hasMovement tells a create with a movement block from one without by comparing its length with the two forms' (the
// components differ by entity, the block's size does not).
func hasMovement(t *testing.T, got []byte, without, with *world.Record) bool {
	t.Helper()
	a, _ := without.Bytes()
	z, _ := with.Bytes()
	if len(a) == len(z) {
		t.Fatal("the movement block adds no bytes")
	}
	return len(got)-len(a) >= len(z)-len(a)
}

// On the real data, Moira's Fade voice pet 0x1ED3 (graph 0F7C node 40) and the Tutorial's weapon-step target 0x1330 (a model
// and a statescript, no class the client builds component 28 from) are created with their transform alone, Junkrat's mine 0x00AE
// and the physics prop 0x036C with a movement block.
// Catches: the model component counted as a mover: the target's create carried a movement state and the stock client left
// the Tutorial at its combat step ("Missing movement component", 0x40135; user's live run on w154).
func TestFadesVoicePetIsCreatedWithoutAMovementBlockOnTheRealData(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store}, 0)
	for _, c := range []struct {
		def   uint64
		mover bool
	}{{guidname.EntityFadeVoice, false}, {guidname.EntityTutorialTarget, false}, {guidname.EntityVenomMine, true}, {guidname.EntityPhysicsProp36C, true}} {
		id, ok := set.MakeEntity(nodes.Making{Maker: 0xA0000999, Definition: c.def, Position: expr.Vec3{X: 1, Y: 2, Z: 3}, Unshown: true})
		if !ok {
			t.Fatalf("%04X not made", c.def&0xFFFF)
		}
		e := set.Get(id)
		got, err := e.Create(0)
		if err != nil {
			t.Fatal(err)
		}
		gotBytes, _ := got.Bytes()
		var comps world.Components
		if c.def == guidname.EntityVenomMine || c.def == guidname.EntityFadeVoice {
			comps = world.Components{{Index: 72, Values: []any{uint32(0xA0000999)}}}
		}
		o := world.DefaultCreate()
		o.Position, o.Rotation = [3]float32{1, 2, 3}, e.Rotation()
		without, _ := world.Create(0, c.def, comps, o)
		withoutBytes, _ := without.Bytes()
		if !c.mover && !bytes.Equal(gotBytes, withoutBytes) {
			t.Errorf("%04X: create %x, want the transform-only %x", c.def&0xFFFF, gotBytes, withoutBytes)
		}
		if c.mover && bytes.Equal(gotBytes, withoutBytes) {
			t.Errorf("%04X: create %x has no movement block", c.def&0xFFFF, gotBytes)
		}
	}
}

// A made entity's create puts its movement state at the set's frame, so that the client takes the movement records sent after
// it: the client keeps the create's state as the newest of the entity's server states and takes a record only when its
// frame is above the newest one's. Junkrat's mine 0x00AE made at frame 4321.
// Catches: the create default (one frame back from 0xFFFFFFFF, frame 0xFFFFFFFE), above every record's frame: the client
// dropped every later record and drew Reinhardt's, Brigitte's and Sigma's barriers where they were made (sh9 entpos,
// 2026-10-31).
func TestAMadeEntitysCreateStateSitsAtItsFrame(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	const frame = 4321
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store}, frame)
	const def = guidname.EntityVenomMine
	id, ok := set.MakeEntity(nodes.Making{Maker: 0xA0000999, Definition: def, Position: expr.Vec3{X: 1, Y: 2, Z: 3}, Unshown: true})
	if !ok {
		t.Fatal("00AE not made")
	}
	e := set.Get(id)
	got, err := e.Create(0)
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, _ := got.Bytes()
	comps := world.Components{{Index: 72, Values: []any{uint32(0xA0000999)}}}
	o := world.DefaultCreate()
	o.Position, o.Rotation = [3]float32{1, 2, 3}, e.Rotation()
	q := o.Rotation
	yaw, tilt, roll := world.EulerUnits([4]float64{float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])})
	o.Movement = &world.Movement{Position: [3]float64{1, 2, 3}, Yaw: yaw, Tilt: tilt, Roll: roll}
	o.FrameBack = 1 // the old default: one frame back from CreateBase
	stale, _ := world.Create(0, def, comps, o)
	staleBytes, _ := stale.Bytes()
	o.FrameBack = int(uint32(world.CreateBase) - frame)
	want, _ := world.Create(0, def, comps, o)
	wantBytes, _ := want.Bytes()
	if bytes.Equal(gotBytes, staleBytes) {
		t.Fatalf("create %x has its state at 0xFFFFFFFE, above every later record's frame", gotBytes)
	}
	if !bytes.Equal(gotBytes, wantBytes) {
		t.Fatalf("create %x, want the state at frame %d: %x", gotBytes, frame, wantBytes)
	}
	if back := entities.CreateFrameBack(frame); uint32(world.CreateBase)-uint32(back) != frame {
		t.Fatalf("CreateFrameBack(%d) = %d puts the state at %d", frame, back, uint32(world.CreateBase)-uint32(back))
	}
}
