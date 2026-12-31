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

// The server poses Lijiang's spawn-door leaf (door 0x1D0E, node 137, opening clip 0x0C80...11 over the Anim state's 2 s) at the
// time a command's step meets it (solid.repose: the time since the Anim state began less leafLag, i.e. the command's arrival tick
// less the begin tick) as the stock client has it in the mover's parent matrix (+0x14F0) for that command frame. MEASURED, s55 stock
// run 20261107-203559 (OW174_MOVEDUMP): the round began (stage 3, the door's Anim state) at tick 4001; every sampled command F came
// in at tick F-2. The client's rows are taken against its own open rows (frames 4292+), so the door's placement drops out. The
// client samples its animation on render time, so a single frame is off by up to a frame's turn (about 1.25 degrees at mid swing).
func TestLijiangDoorLeafPoseMatchesTheClientsParentMatrix(t *testing.T) {
	t.Parallel()
	gamedatatest.Game(t)
	graphs := gamedatatest.Graphs(t)
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt"),
		graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const door, node, opening, playMS, begun = guidname.EntitySpawnDoorLeafA, 137, guidname.AnimDoorOpenClip, 2000, 4001
	clip, linked := graphs.ClipOf(door, opening)
	shapes := library.ObjectShapes(door)
	if !linked || len(shapes) == 0 {
		t.Skip("the door's model or clip is not in the install")
	}
	leaf := func(at float64) props.Quat {
		s := &solid{object: mapobjs.Object{Definition: door, Rotation: [4]float64{0, 0, 0, 1}, Scale: [3]float64{1, 1, 1}},
			shapes: shapes, frames: library.ObjectFrames(door), slide: &slide{definition: door, clips: graphs, library: library}}
		s.buildAt([3]float64{}, props.Quat{0, 0, 0, 1}, 0)
		s.poseAt(opening, at, 0)
		_, turn, _ := nodeFramePose([3]float64{}, props.Quat{0, 0, 0, 1}, [3]float64{1, 1, 1}, s.posed[node], true)
		return turn
	}
	open := leaf(clip.Seconds)
	// the client's +0x14F0 rows y and z (row x, the hinge, is 0.7071,0,-0.7071 on every frame) by command frame
	rest := [2][3]float64{{-0.6937, -0.1935, -0.6937}, {-0.1368, 0.9811, -0.1368}}
	samples := []struct {
		frame int
		y, z  [3]float64
	}{
		{4051, [3]float64{-0.3991, 0.8255, -0.3991}, [3]float64{0.5837, 0.5643, 0.5837}},
		{4053, [3]float64{-0.4106, 0.8141, -0.4106}, [3]float64{0.5757, 0.5807, 0.5757}},
		{4067, [3]float64{-0.5645, 0.6022, -0.5645}, [3]float64{0.4258, 0.7984, 0.4258}},
		{4081, [3]float64{-0.6544, 0.3788, -0.6544}, [3]float64{0.2679, 0.9255, 0.2679}},
		{4082, [3]float64{-0.6646, 0.3415, -0.6646}, [3]float64{0.2415, 0.9399, 0.2415}},
		{4096, [3]float64{-0.7043, 0.0890, -0.7043}, [3]float64{0.0629, 0.9960, 0.0629}},
	}
	dot := func(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
	sum := 0.0
	for _, c := range samples {
		// the turn about the hinge from the open rows: the angle between the y rows, signed by the z row
		client := math.Atan2(dot(c.y, rest[1]), dot(c.y, rest[0])) * 180 / math.Pi
		received := c.frame - 2
		at := clipTime((received-begun)*16+15, playMS, clip.Seconds, leafLagOf(received, received))
		server := 2 * math.Acos(math.Min(1, quatDot(open, leaf(at)))) * 180 / math.Pi
		d := server - client
		sum += d
		t.Logf("frame %d: clip %.4f s, server %.2f degrees from open, client %.2f (%+.2f)", c.frame, at, server, client, d)
		if math.Abs(d) > 1.5 {
			t.Errorf("frame %d: the server's leaf is %.2f degrees from open, the client's %.2f", c.frame, server, client)
		}
	}
	if mean := sum / float64(len(samples)); math.Abs(mean) > 0.5 {
		t.Errorf("the server's leaf is %+.2f degrees off the client's on average: a time base off by %.0f ms", mean, mean/1.2*16)
	}
}
