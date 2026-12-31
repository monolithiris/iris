// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/props"
	"openwatch/internal/testutil"
)

// A hero on an open leaf of a door is kept in the frame of the leaf's node where the door's clip has it, as the leaf's collision body
// is (layer.go tagObstacles, carrierPose: the client's rewound leaf follows the door's animation layer, s68 15cd585b; s64 step
// oracle on stock runs 20261108-044920 and -045048). The posed frame:
// Ilios's and Lijiang's spawn door 0x1D0E hangs its hull on node 137, which its opening clip (alias 0x0C80...11, 0.33 s) turns
// 101 degrees about x (MEASURED, the install). MEASURED, playtest 20261107-1032 (Lijiang door 800008DD): 680 rider rows where the
// stock client's place and the posed-frame server's agree to under 5 cm (riders standing still on a still leaf: no frame test).
func TestARiderOnAnOpenDoorLeafIsKeptInTheLeafsPosedFrame(t *testing.T) {
	t.Parallel()
	gamedatatest.Game(t)
	graphs := gamedatatest.Graphs(t)
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt"),
		graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const door, opening, leaf = guidname.EntitySpawnDoorLeafA, guidname.AnimDoorOpenClip, 137
	shapes := library.ObjectShapes(door)
	clip, linked := graphs.ClipOf(door, opening)
	if len(shapes) == 0 || !linked {
		t.Skip("the door's model or clip is not in the install")
	}
	m := &Match{}
	m.solids = []solid{{
		object:  mapobjs.Object{Placeable: 198, Definition: door, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}},
		shapes:  shapes,
		frames:  library.ObjectFrames(door),
		carries: true,
		slide:   &slide{definition: door, clips: graphs, library: library},
	}}
	s := &m.solids[0]
	s.buildAt([3]float64{}, [4]float32{0, 0, 0, 1}, 0)
	s.poseAt(opening, clip.Seconds, 0)
	posed := s.posed[leaf]
	at, rotation, ok := m.carrierPose(s.object.Entity(), leaf, false)
	if !ok {
		t.Fatal("the door does not carry")
	}
	if posed == (props.Frame{}) {
		t.Fatal("no posed frame for the leaf's node")
	}
	wantAt, wantRotation, _ := nodeFramePose([3]float64{}, props.Quat{0, 0, 0, 1}, [3]float64{1, 1, 1}, posed, true)
	if quatDot(rotation, wantRotation) < 0.999 || math.Abs(at[0]-wantAt[0])+math.Abs(at[1]-wantAt[1])+math.Abs(at[2]-wantAt[2]) > 1e-4 {
		t.Fatalf("the open leaf's carrier frame is %v %v, want its posed frame %v %v", at, rotation, wantAt, wantRotation)
	}
	bindAt, bindRotation, _ := nodeFramePose([3]float64{}, props.Quat{0, 0, 0, 1}, [3]float64{1, 1, 1}, s.frames[leaf], true)
	if quatDot(rotation, bindRotation) > 0.99 {
		t.Fatalf("the open leaf's carrier frame is its bind frame %v %v", bindAt, bindRotation)
	}
	// the hull's collision body is the posed node's (the ground probe's face test, PR #110)
	want, _ := clip.PoseAt(leaf, clip.Seconds)
	turned := false
	for k, o := range s.obstacles {
		if s.shapes[k].Node != leaf {
			continue
		}
		if o.Shape.Body == nil || quatDot(props.Quat(*o.Shape.Body), want.Rotation) < 0.999 {
			t.Fatalf("the open leaf's hull body is %v, want the clip's end pose %v", o.Shape.Body, want.Rotation)
		}
		turned = true
	}
	if !turned {
		t.Fatal("no hull on the leaf's node")
	}
}

func quatDot(a, b props.Quat) float64 {
	dot := 0.0
	for k := range a {
		dot += float64(a[k]) * float64(b[k])
	}
	return math.Abs(dot)
}
