// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"math"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"openwatch/internal/game/barred"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// The body's pose is answered in every graph, not in the graphs a table names: its spawn point (STUConfigVarGetEntityBasePosition) is its feet
// lifted by the constants' natives.spawn_lift, in a graph of any index.
func TestABodysSpawnPointIsAnsweredInEveryGraph(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const body uint32 = 0x80000300
	w := driver.NewBodyWorld(0, 0, body, nil)
	w.Origin = &expr.Vec3{X: 1, Y: 2, Z: 3}
	names := scripttest.Names()
	c := runtime.NewComponent(runtime.Config{Names: names, Entity: body, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := w.Fact(stuname.STUConfigVarGetEntityBasePosition, body, expr.Config{}, inst)
	want := expr.Vec3{X: 1, Y: expr.F32(2 + names.SpawnLift()), Z: 3}
	if !ok || got != want {
		t.Fatalf("the spawn point in graph 0x1234: %v (%v), want %v", got, ok, want)
	}
}

// Echo's CreateEntity (0x19EB n4) turns what it makes by STUConfigVarGetEntityVisualYawInDegrees of herself: the yaw of her transform, which the
// client's evaluator answers in degrees, as STUConfigVarGetEntityYaw's; facing a quarter turn left of +z
// (word 16384) is 90, not the 1.5708 radians the creation then reads it as, and not nothing.
func TestATransformsYawIsAnsweredInDegreesAsTheClientsEvaluatorGivesIt(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 6635, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const body uint32 = 0x80000300
	w := driver.NewBodyWorld(0, 0, body, nil)
	w.Facing = &[2]int{16384, 0}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(6635), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := w.Fact(stuname.STUConfigVarGetEntityVisualYawInDegrees, body, expr.Config{}, inst)
	if f, isNum := got.(float64); !ok || !isNum || f < 89.999 || f > 90.001 {
		t.Fatalf(stuname.STUConfigVarGetEntityVisualYawInDegrees+" of a body facing word 16384: %v (%v), want 90 degrees", got, ok)
	}
}

// Catches: the body's own yaw (STUConfigVarGetEntityYaw) as the word times the unit, 1-2 ulps off the client's: takes atan2f of
// the transform's forward row. Client bits from the kit sweep's #501 rows (2026-11-14: Doomfist, Hanzo, Reinhardt, Ball).
// 1/(1<<22)=2^-22=2 float32 ULPs at |x|~1; cross-CPU atan2f.
func TestTheBodysYawIsTheAtanOfItsTransformsForwardToTheBit(t *testing.T) {
	t.Parallel()
	approx := cmpopts.EquateApprox(1.0/(1<<22), 0)
	const body uint32 = 0x80000300
	for word, want := range map[int]uint32{-14749: 0xC2A20991, -20336: 0xC2DF6B02, -7018: 0xC21A3442, -17742: 0xC2C2EB61, 19099: 0x42D1D3F0} {
		w := driver.NewBodyWorld(0, 0, body, nil)
		w.Facing = &[2]int{word, 0}
		got, ok := w.Fact("STUConfigVarGetEntityYaw", body, expr.Config{}, nil)
		f, isNum := got.(float64)
		if !ok || !isNum || !cmp.Equal(float32(f), math.Float32frombits(want), approx) {
			t.Errorf("STUConfigVarGetEntityYaw facing word %d: %v (%v), want %v", word, got, ok, math.Float32frombits(want))
		}
	}
}

// Catches: STUConfigVarGetEntityYaw of a map entity left unanswered ("the server has no answer", census cv2: 0xC90 n0's StateHero faces
// C8C4C20D(v8370), the spawn point, for every controller pick). answers the named entity's
// transform yaw (atan2f(fwd.x, fwd.z) in degrees): a point turned a quarter turn about +Y faces 90; another body its Yaw;
// an entity the world has none of stays unanswered.
func TestTheYawOfAMapEntityIsItsRotationsForwardInDegrees(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 3216, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const self, point, other, unknown uint32 = 0xA0000101, 0x40001234, 0x80000400, 0x40009999
	w := driver.NewBodyWorld(0, 0, self, nil)
	w.RotationOf = func(entity uint32) ([4]float64, bool) {
		if entity == point {
			return [4]float64{0, 0.70710678, 0, 0.70710678}, true // a quarter turn about +Y: +Z goes to +X
		}
		return [4]float64{}, false
	}
	yaw := -1.5707963
	w.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
		if entity == other {
			return driver.EntityFacts{Yaw: &yaw}, true
		}
		return driver.EntityFacts{}, false
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: self, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(3216), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		entity uint32
		want   float64
	}{{point, 90}, {other, -90}} {
		got, ok := w.Fact(stuname.STUConfigVarGetEntityYaw, tc.entity, expr.Config{"m_entity": expr.Entity{ID: tc.entity}}, inst)
		if f, isNum := got.(float64); !ok || !isNum || f < tc.want-0.001 || f > tc.want+0.001 {
			t.Errorf(stuname.STUConfigVarGetEntityYaw+"(%#x) = %v (%v), want %v degrees", tc.entity, got, ok, tc.want)
		}
	}
	if got, ok := w.Fact(stuname.STUConfigVarGetEntityYaw, unknown, expr.Config{"m_entity": expr.Entity{ID: unknown}}, inst); ok {
		t.Errorf(stuname.STUConfigVarGetEntityYaw+" of an entity the world has none of = %v; want unanswered", got)
	}
}

// Catches: STUConfigVarGetEntityYaw of the body itself left null before it has a facing or a command (D.Va's mech 0x26A reads it in its
// Entry at the spawn, cn1 census 14 reads). The evaluator reads the entity's transform all the same,
// so the yaw the match's facts give the body (its mover's) answers: a quarter turn about +Y is 90 degrees.
func TestABodysOwnYawBeforeAnyCommandIsItsTransforms(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 618, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const body uint32 = 0x80000300
	w := driver.NewBodyWorld(0, 0, body, nil)
	yaw := 1.5707963267948966
	w.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
		if entity == body {
			return driver.EntityFacts{Yaw: &yaw}, true
		}
		return driver.EntityFacts{}, false
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(618), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := w.Fact(stuname.STUConfigVarGetEntityYaw, body, expr.Config{}, inst)
	if f, isNum := got.(float64); !ok || !isNum || f < 89.999 || f > 90.001 {
		t.Fatalf(stuname.STUConfigVarGetEntityYaw+" of a body with no facing or command, transform yaw a quarter turn: %v (%v), want 90", got, ok)
	}
}

// Catches: a body's axes answered from its view. The client's transform takes them from the mover's rotation,
// a yaw, not from the view: up, forward and left stay level; pitch is the class STUConfigVarGetEntityFacingVector's. Forward level is
// client-verified (Mei's wall looking straight down), up and left are the same matrix's rows. Facing a quarter turn left, looking 45 degrees down.
func TestABodysAxesAreLevelWhateverItsView(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const body uint32 = 0x80000300
	w := driver.NewBodyWorld(0, 0, body, nil)
	v := driver.ViewVector(16384, 8192)
	w.View = &v
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		class string
		want  [3]float64
	}{
		{stuname.STUConfigVarGetEntityUpVector, [3]float64{0, 1, 0}},      // up
		{stuname.STUConfigVarGetEntityForwardVector, [3]float64{1, 0, 0}}, // forward: level whatever the pitch
		{stuname.STUConfigVarGetEntityLeftVector, [3]float64{0, 0, -1}},   // left
	} {
		got := w.Native(expr.Config{"$": tc.class}, inst)
		g, isVec := got.(expr.Vec3)
		if !isVec || math.Abs(g.X-tc.want[0]) > 1e-5 || math.Abs(g.Y-tc.want[1]) > 1e-5 || math.Abs(g.Z-tc.want[2]) > 1e-5 {
			t.Errorf("%s of a body viewing yaw 16384 pitch 8192: %v, want %v", tc.class, got, tc.want)
		}
	}
}

// floorCollision is a map whose floor is the plane y = 0.
type floorCollision struct{}

func (floorCollision) RayHit(origin, direction [3]float64, length float64, _ int, _ func([3]float64) bool) (driver.Hit, bool) {
	if direction[1] >= 0 || origin[1] < 0 || origin[1]/-direction[1] > length {
		return driver.Hit{}, false
	}
	return driver.Hit{Distance: origin[1] / -direction[1], Normal: [3]float64{0, 1, 0}}, true
}

// Catches: STUConfigVarIsAboveKillVolume read as "ground below" (graph 0C51 n109), which took the landing of Meteor Strike away on all ground.
// answers: plain ground under the point is false, a damage area between the point and the ground true, a
// damage area under the ground false (the cast shortens the segment), and a map with no damage areas false.
func TestBarredBelowAPointIsADamageAreaOnTheWayDown(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const body uint32 = 0x80000300
	w := driver.NewBodyWorld(0, 0, body, nil)
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	point := expr.Vec3{X: 1, Y: 3, Z: 2}
	for _, tc := range []struct {
		name     string
		c        driver.Collision
		distance float64
		want     bool
	}{
		{"plain ground", areaFloor{}, 50, false},
		{"an area above the ground", areaFloor{top: 2, bottom: 1}, 50, true},
		{"an area under the ground", areaFloor{top: -1, bottom: -5}, 50, false},
		{"no areas known", floorCollision{}, 50, false},
		{"the point alone, in an area", areaFloor{top: 4, bottom: 2}, 0, true},
		{"the point alone, on plain ground", areaFloor{}, 0, false},
	} {
		w.Collision = tc.c
		cfg := expr.Config{"$": stuname.STUConfigVarIsAboveKillVolume, stuname.M_point: point, stuname.M_maxDistanceToCheck: tc.distance}
		if got := w.Native(cfg, inst); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// areaFloor is the plane y = 0 and a damage area between the heights top and bottom when they differ.
type areaFloor struct {
	floorCollision
	top, bottom float64
}

func (areaFloor) BarredHeight() float64 { return barred.Height }

func (a areaFloor) DamageAreaEntry(from, to [3]float64) ([3]float64, bool) {
	if a.top == a.bottom || from[1] < a.bottom || to[1] > a.top {
		return [3]float64{}, false
	}
	return [3]float64{from[0], min(from[1], a.top), from[2]}, true
}

// Catches: a spawn point lifted by a fixed constant whatever the body's mover holds. The client's evaluator answers
// Mover_BodyPosition for an entity with a mover: the feet raised by the mover's body offset (its stance's pogo plus
// the spring's travel), which the command hands the graphs as nodes.Movement.Lift; a crouched body's (0.31 here) is its own.
// With the old 0.75 Winston's dome (0xFA n26, +0.1) stood 0.85 m over the floor (live 2026-11-03: "the barrier floats").
func TestABodysSpawnPointIsItsFeetRaisedByItsMoversLift(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const body uint32 = 0x80000300
	w := driver.NewBodyWorld(0, 0, body, nil)
	w.Origin = &expr.Vec3{X: 1, Y: 2, Z: 3}
	w.Movement = &nodes.Movement{Lift: 0.31, HasLift: true}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := w.Fact(stuname.STUConfigVarGetEntityBasePosition, body, expr.Config{}, inst)
	if want := (expr.Vec3{X: 1, Y: expr.F32(2.31), Z: 3}); !ok || got != want {
		t.Fatalf("the spawn point of a body whose mover lifts it 0.31: %v (%v), want %v", got, ok, want)
	}
}
