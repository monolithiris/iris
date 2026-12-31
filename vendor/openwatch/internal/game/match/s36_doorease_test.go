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

// Lijiang's spawn door leaf (definition 0x1D0E, its hull on node 137) swings open along its clip's own keys: the opening 0x3835
// (0.333 s at 30 per second) keys the leaf on 10 of its 11 frames along 101.2 x (3u^2 - 2u^3), and the door's Anim state plays it
// stretched linearly over its 2 s (m_playOverDuration), so 0.5, 1.0 and 1.5 s after the state begins the leaf has turned 15.8,
// 50.6 and 85.4 degrees from shut. MEASURED, stock client 1.74 (s35 hull probe, run 20261107-135851, world 30 body 2619): the
// leaf's body follows that curve within the log's timing (2.4 degrees at most); the 3 baked samples the server read before
// (0, 50.6, 101.2) gave 25.3 and 75.9 degrees at 0.5 and 1.5 s.
func TestLijiangSpawnDoorLeafSwingsAlongItsClipsKeys(t *testing.T) {
	t.Parallel()
	gamedatatest.Game(t)
	graphs := gamedatatest.Graphs(t)
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt"),
		graphs, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const door, node, opening, playMS, full = guidname.EntitySpawnDoorLeafA, 137, guidname.AnimDoorOpenClip, 2000, 101.18
	clip, linked := graphs.ClipOf(door, opening)
	shapes := library.ObjectShapes(door)
	if !linked || len(shapes) == 0 {
		t.Skip("the door's model or clip is not in the install")
	}
	at, rotation := [3]float64{63.236, 273.4, 340.684}, props.Quat{0, -0.3827, 0, -0.9239}
	leaf := func(elapsedMS int) props.Quat {
		s := &solid{object: mapobjs.Object{Definition: door, Position: at, Rotation: [4]float64{0, -0.3827, 0, -0.9239}, Scale: [3]float64{1, 1, 1}},
			shapes: shapes, frames: library.ObjectFrames(door), slide: &slide{definition: door, clips: graphs, library: library}}
		s.buildAt(at, rotation, 0)
		// as solid.repose scales the time since the Anim state began to the clip
		s.poseAt(opening, float64(elapsedMS)/1000*clip.Seconds/(float64(playMS)/1000), 0)
		frame, ok := s.posed[node]
		if !ok {
			frame, ok = s.frames[node]
		}
		_, turn, _ := nodeFramePose(at, rotation, [3]float64{1, 1, 1}, frame, ok)
		return turn
	}
	shut := leaf(0)
	for _, ms := range []int{500, 1000, 1500, 2000} {
		u := float64(ms) / playMS
		want := full * u * u * (3 - 2*u)
		got := 2 * math.Acos(math.Min(1, math.Abs(quatDot(shut, leaf(ms))))) * 180 / math.Pi
		if math.Abs(got-want) > 1 {
			t.Errorf("%d ms into the opening the leaf has turned %.2f degrees, the clip's keys %.2f", ms, got, want)
		}
	}
}
