// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: a made entity's graphs reading another entity's forward / left axis (STUConfigVarGetEntityForwardVector / STUConfigVarGetEntityLeftVector) as null. The
// Torbjörn turret controller's aim (0x0070 n31 m_dir = its pawn's hard point + forward*3 + #954*left - the hard point)
// came back null because the made world answered none of these facts (lv6). A made entity facing +X has forward (1,0,0) and
// left (0,0,-1).
func TestAMadeEntityReadsAnotherEntitysAxes(t *testing.T) {
	t.Parallel()
	pawn := &Entity{ID: 9, Yaw: math.Pi / 2}
	w := &entityWorld{set: &Set{byID: map[uint32]*Entity{9: pawn}}, entity: &Entity{ID: 7}}
	for class, want := range map[string]expr.Vec3{forwardAxisClass: {X: 1}, leftAxisClass: {Z: -1}} {
		got, ok := w.Fact(class, 9, expr.Config{"$": class}, nil)
		v, isVec := got.(expr.Vec3)
		if !ok || !isVec || math.Abs(float64(v.X-want.X)) > 1e-6 || math.Abs(float64(v.Y-want.Y)) > 1e-6 || math.Abs(float64(v.Z-want.Z)) > 1e-6 {
			t.Errorf("%s of a made entity facing +X = %v (%v), want %v", class, got, ok, want)
		}
	}
	if _, ok := w.Fact(forwardAxisClass, 12, expr.Config{"$": forwardAxisClass}, nil); ok {
		t.Errorf("the forward axis of an entity nobody knows was answered, want none")
	}
}

// Catches: a made entity's own graphs reading its yaw (STUConfigVarGetEntityYaw, the transform forward's
// atan2(x, z) in degrees) as null (09BB at the made entities 15DE/103A, cn1 census 30 reads). A made entity facing +X has
// yaw 90; one facing -Z 180; an entity the world has none of is unanswered.
func TestAMadeEntityReadsItsYawInDegrees(t *testing.T) {
	t.Parallel()
	w := &entityWorld{set: &Set{byID: map[uint32]*Entity{7: {ID: 7, Yaw: math.Pi / 2}, 8: {ID: 8, Yaw: -math.Pi}}}, entity: &Entity{ID: 7}}
	for id, want := range map[uint32]float64{7: 90, 8: 180} {
		got, ok := w.Fact(yawClass, id, expr.Config{"$": yawClass}, nil)
		if d, isNum := got.(float64); !ok || !isNum || math.Abs(d-want) > 1e-4 {
			t.Errorf("yaw of entity %d = %v (%v), want %v", id, got, ok, want)
		}
	}
	if _, ok := w.Fact(yawClass, 12, expr.Config{"$": yawClass}, nil); ok {
		t.Error("yaw of an entity the world has none of was answered")
	}
}

// Catches: a made entity's own graphs reading its pitch (STUConfigVarGetEntityPitch) as null (09BB/11F2 SetVar #502 at the made
// entities 15DE/103A, cn3 census 30 reads). without a view component reads the world rotation's matrix
// element 9 through the client's asin in degrees: an upright made entity has 0, a
// rotation of 30 degrees about +X has -30 (asin(-0.5), exact in the polynomial); an entity the world has none of is
// unanswered.
func TestAMadeEntityReadsItsPitchFromItsRotation(t *testing.T) {
	t.Parallel()
	w := &entityWorld{set: &Set{byID: map[uint32]*Entity{7: {ID: 7, Yaw: math.Pi / 2}}}, entity: &Entity{ID: 7}}
	if got, ok := w.Fact(pitchClass, 7, expr.Config{"$": pitchClass}, nil); !ok || got != float64(0) {
		t.Errorf("pitch of an upright made entity = %v (%v), want 0", got, ok)
	}
	s, c := math.Sincos(math.Pi / 12)
	if got := rotationPitch([4]float32{float32(s), 0, 0, float32(c)}); math.Abs(got+30) > 1e-3 {
		t.Errorf("pitch of a 30 degree turn about +X = %v, want -30", got)
	}
	if _, ok := w.Fact(pitchClass, 12, expr.Config{"$": pitchClass}, nil); ok {
		t.Error("pitch of an entity the world has none of was answered")
	}
}

// Catches: a made entity's forward and left answered from its yaw alone, level, while its up was its whole rotation's row 1: the client's three
// evaluators read rows of one matrix. An arrow aimed 45 degrees down (Set.Aim, as
// FlightOver does for Dragonstrike) has a forward 45 degrees down; a mine on a wall facing +X has the left and forward of its surface.
func TestAMadeEntitysForwardAndLeftAreRowsOfItsRotation(t *testing.T) {
	t.Parallel()
	set := &Set{byID: map[uint32]*Entity{7: {ID: 7}, 8: {ID: 8}, 9: {ID: 9, Yaw: math.Pi / 2}}}
	set.Aim(8, [3]float64{0, -1, 1})
	w := &entityWorld{set: set, entity: &Entity{ID: 7}}
	s := math.Sqrt2 / 2
	for _, tc := range []struct {
		id    uint32
		class string
		want  expr.Vec3
	}{
		{7, forwardAxisClass, expr.Vec3{Z: 1}},
		{7, leftAxisClass, expr.Vec3{X: 1}},
		{8, forwardAxisClass, expr.Vec3{Y: -s, Z: s}},
		{8, leftAxisClass, expr.Vec3{X: 1}},
		{9, forwardAxisClass, expr.Vec3{X: 1}},
		{9, leftAxisClass, expr.Vec3{Z: -1}},
	} {
		got, ok := w.Fact(tc.class, tc.id, expr.Config{"$": tc.class}, nil)
		v, isVec := got.(expr.Vec3)
		if !ok || !isVec || math.Abs(float64(v.X-tc.want.X)) > 1e-5 || math.Abs(float64(v.Y-tc.want.Y)) > 1e-5 || math.Abs(float64(v.Z-tc.want.Z)) > 1e-5 {
			t.Errorf("%s of entity %d = %v (%v), want %v", tc.class, tc.id, got, ok, tc.want)
		}
	}
}

// Catches: Junkrat's mine graph 096B n52 reading the mine's up axis (STUConfigVarGetEntityUpVector of its owner, the mine) as null: the
// knock's origin (owner + 0.2 * it) and direction (-it) were null. calls the transform and answers
// row 1 (matrix +0x10): the rotation applied to (0, 1, 0). An upright made entity's is (0, 1, 0); a mine stuck to a wall
// facing +X answers the wall's normal; an entity nobody knows is unanswered.
func TestAMadeEntityReadsItsUpAxis(t *testing.T) {
	t.Parallel()
	wall := &Entity{ID: 8, Yaw: math.Pi / 2, HasUp: true, Up: [3]float64{1, 0, 0}}
	w := &entityWorld{set: &Set{byID: map[uint32]*Entity{7: {ID: 7, Yaw: 1.2}, 8: wall}}, entity: &Entity{ID: 7}}
	for id, want := range map[uint32]expr.Vec3{7: {Y: 1}, 8: {X: 1}} {
		got, ok := w.Fact(upAxisClass, id, expr.Config{"$": upAxisClass}, nil)
		v, isVec := got.(expr.Vec3)
		if !ok || !isVec || math.Abs(float64(v.X-want.X)) > 1e-5 || math.Abs(float64(v.Y-want.Y)) > 1e-5 || math.Abs(float64(v.Z-want.Z)) > 1e-5 {
			t.Errorf("up axis of entity %d = %v (%v), want %v", id, got, ok, want)
		}
	}
	if _, ok := w.Fact(upAxisClass, 12, expr.Config{"$": upAxisClass}, nil); ok {
		t.Errorf("the up axis of an entity nobody knows was answered, want none")
	}
	// rows 0 and 2 of the same rotation are the left and forward axes the matrix puts beside it
	if f := rotationAxis(wall.Rotation(), 2); math.Abs(float64(f.Z)-1) > 1e-5 {
		t.Errorf("forward of the wall mine = %v, want (0,0,1) (the yaw flattened onto the wall)", f)
	}
}

// Catches (ex3): Junkrat's mine 096B destroys itself (n55 ModifyHealth 9999, the destroy) and in the rest of that frame
// reads its own health (n10 STUConfigVarGetEntityCombinedHealth) and up axis (n52 STUConfigVarGetEntityUpVector, the knock) of GetOwner = the mine: removed from
// the set at once, both read null (2 reads each in the far-mine bench, 30 in e2e). The entity answers until the frame ends.
func TestAnEntityGoneThisFrameStillAnswersItsGraphs(t *testing.T) {
	t.Parallel()
	mine := &Entity{ID: 7, Yaw: 1.2}
	s := &Set{byID: map[uint32]*Entity{7: mine}, frame: 40}
	s.list = []*Entity{mine}
	w := &entityWorld{set: s, entity: mine}
	s.remove(mine, "test")
	if got, ok := w.Fact(upAxisClass, 7, expr.Config{"$": upAxisClass}, nil); !ok || got != (expr.Vec3{Y: 1}) {
		t.Errorf("up axis of the mine in the frame it went = %v (%v), want (0,1,0)", got, ok)
	}
	if !w.inWorld(7) {
		t.Errorf("the mine is out of the world in the frame it went; want in until the frame ends")
	}
	s.frame++
	if _, ok := w.Fact(upAxisClass, 7, expr.Config{"$": upAxisClass}, nil); ok {
		t.Errorf("the mine answered a frame after it went; want none")
	}
}
