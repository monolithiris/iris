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

// Lijiang Control's spawn double door (placeables 2269/2270, entities 800008DD/800008DE, definitions 0x1D0E/0x1D11, both at
// 63.236 273.4 340.684 turned 45 degrees) hangs its leaf hulls where the stock client's physics bodies are, shut and open.
// MEASURED, stock client 1.74 replaying playtest 20261107-1032 (s35 hull probe, OW174_HULLPROBE_AT): world 30 bodies 2619 (node 137
// of 0x1D0E) and 2620 (node 142 of 0x1D11) stand at these places, in these rotations before the round and once the door is open.
func TestLijiangSpawnDoorLeavesHangWhereTheClientsBodiesDo(t *testing.T) {
	t.Parallel()
	gamedatatest.Game(t)
	graphs := gamedatatest.Graphs(t)
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt"),
		graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const opening = guidname.AnimDoorOpenClip
	at, rotation := [3]float64{63.236, 273.4, 340.684}, props.Quat{0, -0.3827, 0, -0.9239}
	for _, c := range []struct {
		door       uint64
		node       uint32
		place      [3]float64
		shut, open props.Quat
	}{
		{guidname.EntitySpawnDoorLeafA, 137, [3]float64{55.4194, 267.5591, 336.4566}, props.Quat{-0.00003, 0.38268, 0.00001, 0.92388}, props.Quat{-0.71378, 0.24297, 0.29566, 0.58657}},
		{guidname.EntitySpawnDoorLeafB, 142, [3]float64{45.2125, 271.3627, 349.5767}, props.Quat{-0.00075, 0.54477, -0.00109, 0.83859}, props.Quat{-0.47794, 0.44854, 0.30919, 0.68905}},
	} {
		clip, linked := graphs.ClipOf(c.door, opening)
		shapes := library.ObjectShapes(c.door)
		if !linked || len(shapes) == 0 {
			t.Skip("the door's model or clip is not in the install")
		}
		for _, end := range []bool{false, true} {
			s := &solid{object: mapobjs.Object{Definition: c.door, Position: at, Rotation: [4]float64{0, -0.3827, 0, -0.9239}, Scale: [3]float64{1, 1, 1}},
				shapes: shapes, frames: library.ObjectFrames(c.door), slide: &slide{definition: c.door, clips: graphs, library: library}}
			s.buildAt(at, rotation, 0)
			elapsed, want := 0.0, c.shut
			if end {
				elapsed, want = clip.Seconds, c.open
			}
			s.poseAt(opening, elapsed, 0)
			frame, ok := s.posed[c.node]
			if !ok {
				frame, ok = s.frames[c.node]
			}
			place, turn, _ := nodeFramePose(at, rotation, [3]float64{1, 1, 1}, frame, ok)
			if math.Abs(place[0]-c.place[0])+math.Abs(place[1]-c.place[1])+math.Abs(place[2]-c.place[2]) > 0.003 || quatDot(turn, want) < 0.9999 {
				t.Errorf("door %X node %d (open %v) hangs at %v %v, the client's body at %v %v", c.door, c.node, end, place, turn, c.place, want)
			}
		}
	}
}
