// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"math"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/models"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// The body 0x1C's hand (the hard point 0x55 of its model 0x11F) under the first frame of the hook's throw (alias 0x3B, which its
// model's set 0x2A plays as the clip 0x311) is placed where the body stands and faces: in the model's frame it is 0.09 m to the
// body's right, 1.16 m up and 0.24 m forward (TestTheHooksThrowPosesTheThrowersHand), so a body at (10, 2, -4) facing +x has it
// at (10.24, 3.16, -3.91); another entity, an alias the set does not answer and a world with no animations are not posed.
func TestTheBodysHandIsPosedWhereItStandsAndFaces(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	const body, set, throw, hand = 7, guidname.SetWidowmakerBlend, guidname.AnimHookThrow, guidname.HardPointHand
	w := driver.NewBodyWorld(0, 0, body, nil)
	w.Model, w.Animations = store.Bodies()[guidname.EntityWidowmaker].Model, models.New(store)
	w.Origin = &expr.Vec3{X: 10, Y: 2, Z: -4}
	w.Facing = &[2]int{16384, 0} // a quarter turn: facing +x
	at, ok := w.PosedNodeInWorld(body, hand, []uint64{set}, throw, 0)
	want := expr.Vec3{X: 10.244, Y: 3.157, Z: -3.915}
	if !ok || math.Abs(at.X-want.X) > 0.005 || math.Abs(at.Y-want.Y) > 0.005 || math.Abs(at.Z-want.Z) > 0.005 {
		t.Fatalf("the posed hand is at %v (%v), want %v", at, ok, want)
	}
	// the throw's rows follow the aim (animset.AimInputs, up negative in s16): looking up the hand is higher, looking down lower
	for _, c := range []struct {
		pitch  int
		higher bool
	}{{-12000, true}, {12000, false}} {
		w.Facing = &[2]int{16384, c.pitch}
		aimed, ok := w.PosedNodeInWorld(body, hand, []uint64{set}, throw, 0)
		if !ok || (aimed.Y > at.Y) != c.higher || math.Abs(aimed.Y-at.Y) < 0.05 {
			t.Errorf("at pitch %d the hand is at %v (%v), level %v", c.pitch, aimed, ok, at)
		}
	}
	w.Facing = &[2]int{16384, 0}
	if _, ok := w.PosedNodeInWorld(body+1, hand, []uint64{set}, throw, 0); ok {
		t.Error("another entity's hand was posed")
	}
	if _, ok := w.PosedNodeInWorld(body, hand, []uint64{set}, 0x0C80000000FFFFFF, 0); ok {
		t.Error("an alias the set does not answer was posed")
	}
	w.Animations = nil
	if _, ok := w.PosedNodeInWorld(body, hand, []uint64{set}, throw, 0); ok {
		t.Error("a world with no animations posed the hand")
	}
}

// STUConfigVarGetEntityHardPointPosition answers where a hard point of an entity's model is in the world: the body's own model's in its
// bind pose where it stands and faces, another entity's as the match places it (HardPoint); none for an entity whose model
// is not known. After commit e41c67d0.
func TestTheHardPointOfAnEntitysModelIsAnswered(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	const body, other, hand = 7, 9, guidname.HardPointHand
	w := driver.NewBodyWorld(0, 0, body, nil)
	w.Model, w.Animations = store.Bodies()[guidname.EntityWidowmaker].Model, models.New(store)
	w.Origin = &expr.Vec3{X: 10, Y: 2, Z: -4}
	w.Facing = &[2]int{0, 0}
	empty, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body, World: w, Registry: nodes.New(), Graphs: empty})
	inst, err := c.Create(empty.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	cfg := expr.Config{"$": stuname.STUConfigVarGetEntityHardPointPosition, "m_hardPoint": map[string]any{"$": "STUConfigVarHardPoint", "m_hardPoint": "0x0DC0000000000055"}}
	got, ok := w.Fact(stuname.STUConfigVarGetEntityHardPointPosition, body, cfg, inst)
	bind, _, _ := models.New(store).Node(w.Model, hand, 0)
	want := expr.Vec3{X: 10 + float64(bind[0]), Y: 2 + float64(bind[1]), Z: -4 + float64(bind[2])}
	if v, isVec := got.(expr.Vec3); !ok || !isVec || math.Abs(v.X-want.X) > 1e-6 || math.Abs(v.Y-want.Y) > 1e-6 || math.Abs(v.Z-want.Z) > 1e-6 {
		t.Fatalf("the body's hard point is %v (%v), want %v", got, ok, want)
	}
	if _, ok := w.Fact(stuname.STUConfigVarGetEntityHardPointPosition, other, cfg, inst); ok {
		t.Error("an entity whose model is not known has a hard point")
	}
	w.HardPoint = func(entity uint32, node uint64) (expr.Vec3, bool) { return expr.Vec3{X: 1}, entity == other }
	if got, ok := w.Fact(stuname.STUConfigVarGetEntityHardPointPosition, other, cfg, inst); !ok || got != (expr.Vec3{X: 1}) {
		t.Errorf("another entity's hard point is %v (%v), want the match's (1, 0, 0)", got, ok)
	}
}
