// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// s175createOf decodes the create a viewer joining now gets of a running object (Match.objectCreate).
func s175createOf(t *testing.T, a *bench, entity uint32) *servertest.Create {
	t.Helper()
	o := a.m.byID[entity]
	record, err := a.m.objectCreate(0, uint32(o.Placeable), o)
	if err != nil {
		t.Fatal(err)
	}
	data, err := record.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	c, err := servertest.ReadCreate(data)
	if err != nil {
		t.Fatalf("object %08X's create does not read: %v", entity, err)
	}
	if c.Movement == nil {
		t.Fatalf("object %08X's create carries no movement block", entity)
	}
	return c
}

// s175recordOf is the record a viewer that has had the object for a while is sent this tick (Match.objectMovements).
func s175recordOf(t *testing.T, a *bench, entity uint32) world.Movement {
	t.Helper()
	viewer := &Player{}
	viewer.seen.add(entity, true)
	turn := standingTurn{tick: a.m.tick, first: map[uint32]int{entity: a.m.tick}, since: a.m.tick - 1}
	for _, u := range a.m.objectMovements(viewer, turn, nil) {
		if u.Entity == entity {
			return *u.Movement
		}
	}
	t.Fatalf("no record of object %08X this tick", entity)
	return world.Movement{}
}

// A late joiner's create of a door leaf carries the layer its StateAnim holds, the same state the records of a viewer that has the
// door carry: the create's movement block is the client's first state of the entity (create reader on the
// create's state, the pose part read by at +0x180), and with no layer the client's rewind scope poses the leaf at identity
// (s68's probe: shut) until the next record. Nepal's leaf 0x80000C45 holds the closing clip, alias 0x15, at phase 1. Catches: the
// create's state taken from the pose alone (s168c), with no layer.
func TestALateJoinersDoorLeafCreateCarriesItsLayer(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapNepal, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Nepal in the map list")
	}
	dir := os.Getenv("OW_COLLISION_CACHE")
	if dir == "" {
		dir = filepath.Join(gamedatatest.RepoRoot(t), "local", "collision")
	}
	if _, err := os.Stat(filepath.Join(dir, "04B7.col")); err != nil {
		t.Skip("no Nepal collision (04B7.col) in ", dir)
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt"),
		gamedatatest.Graphs(t), quiet{})
	if err != nil {
		t.Fatal(err)
	}
	game.Placeables = enteredOf(t, game.MapGUID, game.ModeGUID)
	a := newBenchWith(t, game, func(d *Deps) { d.Collision = library })
	blue, red := a.join(1, "blue", 0), a.join(2, "red", 1)
	for _, p := range []*Player{blue, red} {
		a.spawn(p)
		a.pick(p, Echo)
	}
	library.Wait()
	const leaf = 0x80000C45
	for i := 0; i < 62*3; i++ {
		a.skipIdle(blue, 1, stageSetup)
		a.step()
	}
	c := s175createOf(t, a, leaf)
	want := s175recordOf(t, a, leaf)
	if !want.Pose.Present || want.Pose.Alias != 0x15 {
		t.Fatalf("the leaf's record has the layer %+v, want the closing alias 0x15", want.Pose)
	}
	got := c.Movement.Pose
	if !got.Present || got.Alias != want.Pose.Alias || math.Abs(float64(got.Phase-want.Pose.Phase)) > 1.0/65534 {
		t.Errorf("the leaf's create has the layer %+v, want the record's %+v", got, want.Pose)
	}
	if f := c.Movement.FrameOf(uint32(world.CreateBase)); f != uint32(a.m.tick) {
		t.Errorf("the create's state is keyed at frame %d, want the tick %d", f, a.m.tick)
	}
}

// A viewer created while the cart rolls gets the cart's state of the tick it is written in: the create's place, turn, speed and
// layer (the 3 s wheel loop, alias 0x138) are the record of that tick, keyed at that frame, and the next tick's record goes on from
// it by the speed it said (no jump between the create and the records). Gibraltar, one pusher.
func TestALateJoinersCartCreateIsTheRecordOfItsTick(t *testing.T) {
	t.Parallel()
	c := newCartRun(t, nil)
	c.tick(31)
	entity := c.cart.Entity()
	create := s175createOf(t, c.a, entity)
	want := s175recordOf(t, c.a, entity)
	got := create.Movement.Movement
	if f := create.Movement.FrameOf(uint32(world.CreateBase)); f != uint32(c.a.m.tick) {
		t.Errorf("the create's state is keyed at frame %d, want the tick %d", f, c.a.m.tick)
	}
	speed := 0.0
	for k := range got.Position {
		if math.Abs(got.Position[k]-want.Position[k]) > 1.0/1024 || math.Abs(got.Velocity[k]-want.Velocity[k]) > 1.0/64 {
			t.Fatalf("the create stands at %v moving %v, the tick's record at %v moving %v", got.Position, got.Velocity, want.Position, want.Velocity)
		}
		speed += want.Velocity[k] * want.Velocity[k]
	}
	if speed == 0 {
		t.Fatal("the cart does not move after a second of one pusher")
	}
	if got.Yaw != want.Yaw || got.Tilt != want.Tilt || got.Pose.Alias != want.Pose.Alias ||
		math.Abs(float64(got.Pose.Phase-want.Pose.Phase)) > 1.0/65534 {
		t.Errorf("the create's turn %d/%d layer %+v, the record's %d/%d layer %+v", got.Yaw, got.Tilt, got.Pose, want.Yaw, want.Tilt, want.Pose)
	}
	c.tick(1)
	next := s175recordOf(t, c.a, entity)
	var gap float64
	for k := range got.Position {
		d := next.Position[k] - (got.Position[k] + got.Velocity[k]*world.TickSeconds)
		gap += d * d
	}
	if gap = math.Sqrt(gap); gap > 0.01 {
		t.Errorf("the next tick's record stands %.4f m off the create's place moved on by its speed (%v + %v*dt, record %v)",
			gap, got.Position, got.Velocity, next.Position)
	}
	t.Logf("cart %08X speed %.3f m/s, layer %+v, next record %.5f m from the create's extrapolation", entity, math.Sqrt(speed), got.Pose, gap)
}
