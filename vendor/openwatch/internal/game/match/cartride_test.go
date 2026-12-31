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
	"openwatch/internal/game/path"
	"openwatch/internal/game/world"
	"openwatch/internal/testutil"
)

// A rider on King's Row's cart (definition 0x209A, carried on node 2) stands in the frame the cart's playing clip gives node 2. The
// definition has no StateAnim clips of its own: its graph (0xD57) plays alias 0x...01 (clip 0x1142, a 3 s loop) while the cart waits,
// 0x...08 (0x1168, 4.67 s) as it starts and 0x...138 (0x1131, a 3 s loop) while it rolls, from its model's blend set (graphmap
// setClipsOf). CLIENT (s68, stock run 20261108-050944, dll memo of the rider's parent 8000028F sub 2): the frame rises from 1.908 to
// 2.223 m as the cart rolls; the server's frame stayed at bind (1.906) without the clips.
func TestACartsRiderFrameFollowsTheRollingClipsNode(t *testing.T) {
	t.Parallel()
	gamedatatest.Game(t)
	graphs := gamedatatest.Graphs(t)
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt"),
		graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const cart, waiting, rolling, node = guidname.EntityPayload209A, guidname.AnimPayloadWaiting, guidname.AnimPayloadRolling, 2
	shapes := library.ObjectShapes(cart)
	clip, linked := graphs.ClipOf(cart, rolling)
	if len(shapes) == 0 {
		t.Skip("the cart's model is not in the install")
	}
	if !linked || math.Abs(clip.Seconds-3) > 1e-3 {
		t.Fatalf("the cart's rolling alias links %v (%v s), want its set's 3 s clip", linked, clip.Seconds)
	}
	m := &Match{}
	m.solids = []solid{{
		object:  mapobjs.Object{Placeable: 1, Definition: cart, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}},
		shapes:  shapes,
		frames:  library.ObjectFrames(cart),
		carries: true,
		slide:   &slide{definition: cart, clips: graphs, library: library},
	}}
	s := &m.solids[0]
	s.buildAt([3]float64{}, [4]float32{0, 0, 0, 1}, 0)
	height := func(alias uint64, at float64) float64 {
		s.poseAt(alias, at, 0)
		posed, _, ok := m.carrierPose(s.object.Entity(), node, false)
		if !ok {
			t.Fatal("the cart does not carry")
		}
		return posed[1]
	}
	// the frames with no clip hold the rest pose (graph.Store.IdlePose), so the rise is the rolling clip's over the waiting one's,
	// which the client has at bind
	if r := height(rolling, loopTime(4.5, clip.Seconds)) - height(waiting, 1.5); r < 0.25 || r > 0.35 {
		t.Fatalf("the rolling cart's node 2 rises %.3f m over the waiting one's, want the client's 0.28-0.32 m", r)
	}
}

// An object a route orients turns as its records do (runnerMovement): the yaw of the route's tangent, then the pitch of it with
// the Tilt the record carries (minus the pitch) about x, no roll (solid.tilted).
func TestARoutedObjectsTurnIsItsRecordsYawAndTilt(t *testing.T) {
	t.Parallel()
	s := &solid{}
	tangent := [3]float32{-0.2245, -0.0489, 0.9732} // King's Row's cart at its start (s68 run 20261108-060201)
	q := s.tilted(path.Heading(tangent), path.Pitch(tangent))
	yaw, tilt, roll := world.EulerUnits([4]float64{float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])})
	if want := yawUnits(path.Heading(tangent)); abs(yaw-want) > 1 || abs(tilt+yawUnits(path.Pitch(tangent))) > 1 || roll != 0 {
		t.Fatalf("the turn's units are yaw %d tilt %d roll %d, want the record's %d %d 0", yaw, tilt, roll, want, -yawUnits(path.Pitch(tangent)))
	}
	forward := quatRow(q, 2)
	if math.Abs(forward[1]-float64(tangent[1])) > 1e-3 {
		t.Fatalf("the turned forward is %v, want the tangent %v", forward, tangent)
	}
}
