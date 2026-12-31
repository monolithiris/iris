// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package models_test

import (
	"math"
	"testing"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/models"
	"openwatch/internal/game/props"
)

// none is graph data that holds no model, clip or set.
type none struct{}

func (none) Skeleton(uint64) (*props.Skeleton, []props.HitVolume, bool)   { return nil, nil, false }
func (none) ClipPose(uint64) (map[uint32]props.BonePose, bool)            { return nil, false }
func (none) BakedRig(uint64) *props.BakedRig                              { return nil }
func (none) ClipPoseAt(uint64, float64) (map[uint32]props.BonePose, bool) { return nil, false }
func (none) ClipLayer(uint64) (bool, bool)                                { return false, false }
func (none) BlendSet(uint64) *animset.Set                                 { return nil }
func (none) ModelBlendSet(uint64) uint64                                  { return 0 }

// A model the data lacks is no model: no skeleton, no hit volumes, no node, no clip; and a nil library knows none.
func TestAModelTheDataLacksIsNone(t *testing.T) {
	t.Parallel()
	l := models.New(none{})
	if _, ok := l.Skeleton(7); ok {
		t.Fatal("a missing model has a skeleton")
	}
	if v := l.HitVolumes(7, 0); v != nil {
		t.Fatalf("a missing model has hit volumes %v", v)
	}
	if _, _, ok := l.Node(7, 1, 0); ok {
		t.Fatal("a missing model has a node")
	}
	if _, ok := l.ClipAt(9, 1, 0, nil); ok {
		t.Fatal("a missing set plays a clip")
	}
	var nothing *models.Library
	if _, ok := nothing.Skeleton(7); ok || nothing.HitVolumes(7, 0) != nil || nothing.ModelBlendSet(7) != 0 {
		t.Fatal("no library knows a model")
	}
}

// The hook's body names the set its model plays from (0x2A, through its model component), and the hook's throw (alias 0x3B)
// is a blend of nine clips over a plane whose centre is 0x311: there the hand's hard point 0x55 is low in front of the chest,
// 0.24 m forward, 1.16 m over the feet and 0.09 m to the right (the model's x is the left). vm's hand-pose test
// , on the graph data's skeleton and first frame.
func TestTheHooksThrowPosesTheThrowersHand(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	l := models.New(store)
	const body, model, set, throw, hand = guidname.EntityWidowmaker, guidname.ModelWidowmaker, guidname.SetWidowmakerBlend, guidname.AnimHookThrow, guidname.HardPointHand
	if got := store.Bodies()[body].Model; got != model {
		t.Fatalf("the body's model is %X, want %X", got, uint64(model))
	}
	if got := l.ModelBlendSet(body); got != set {
		t.Fatalf("the body's model set is %X, want %X", got, uint64(set))
	}
	clip, ok := l.ClipAt(set, throw, 0, nil)
	if !ok || clip != guidname.ClipHookThrowLevel {
		t.Fatalf("the throw's centre clip is %X (%v), want 0x311", clip, ok)
	}
	// The blend's drivers read the set's parameters 0x800000B6 (x, wrapped) and 0x80000014 (y, clamped) through the tree's
	// slots: the y parameter at 1 plays the clip at (0, 1), at -0.6 the downward row's 0x3845, the x one at 0.3 the clip at
	// (0.5, 0).
	for _, c := range []struct {
		x, y float64
		want uint64
	}{{0, 1, guidname.ClipHookThrowUp}, {0, -0.6, guidname.ClipHookThrowDown}, {0.3, 0, guidname.ClipHookThrowSide}} {
		in := func(param uint32) float64 {
			return map[uint32]float64{0x800000B6: c.x, 0x80000014: c.y}[param]
		}
		if got, ok := l.ClipAt(set, throw, 0, in); !ok || got != c.want {
			t.Errorf("the throw's clip at (%v, %v) is %X (%v), want %X", c.x, c.y, got, ok, c.want)
		}
	}
	at, _, ok := l.Node(model, hand, clip)
	want := [3]float32{-0.085, 1.157, 0.244}
	if !ok || math.Abs(float64(at[0]-want[0])) > 0.005 || math.Abs(float64(at[1]-want[1])) > 0.005 || math.Abs(float64(at[2]-want[2])) > 0.005 {
		t.Errorf("the hand under the throw's first frame is at %v (%v), want %v", at, ok, want)
	}
	// the bind pose puts the hand by the hip, 0.4 m to the side (vm's 3f81ba07): the clip moves it
	if bind, _, ok := l.Node(model, hand, 0); !ok || math.Abs(float64(bind[0]-at[0])) < 0.2 {
		t.Errorf("the hand in the bind pose is at %v (%v), not beside the hip", bind, ok)
	}
}

// A training bot's model (0x312E, its body 0x1403's) has seven hit volumes, the head the one of the critical region
// 0x0DA000000000000D; under the first frame of its armed pose (0x3A08) the head sphere is 1.98 m over its feet and its arms
// reach 0.86 m forward, under the unarmed one (0x3990) they hang (vm's volumes_test.go figures, measured from the install).
func TestABotsHitVolumesComeFromItsModelUnderItsPose(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	l := models.New(store)
	model := store.Bodies()[guidname.EntityTrainingBot16B].Model
	armed, hung := l.HitVolumes(model, guidname.ClipBotArmed), l.HitVolumes(model, guidname.ClipBotUnarmed)
	if len(armed) != 7 || len(hung) != 7 {
		t.Fatalf("model %X: %d armed and %d hung volumes, want 7", model, len(armed), len(hung))
	}
	near := func(a props.Vec, x, y, z float32) bool {
		return math.Abs(float64(a[0]-x)) < 0.001 && math.Abs(float64(a[1]-y)) < 0.001 && math.Abs(float64(a[2]-z)) < 0.001
	}
	if head := armed[0]; head.Region != guidname.HitPartHead || head.Radius != 0.44 || !near(head.A, 0, 1.9794, -0.0076) {
		t.Errorf("the head: %+v", head)
	}
	if arm := armed[1]; !near(arm.A, 0.5516, 1.3998, -0.0083) || !near(arm.B, 0.5516, 1.3998, 0.8647) {
		t.Errorf("the armed right arm: %+v", arm)
	}
	if arm := hung[1]; !near(arm.A, 0.5516, 1.4619, -0.0083) || !near(arm.B, 0.5517, 0.5889, -0.0082) {
		t.Errorf("the hung right arm: %+v", arm)
	}
}
