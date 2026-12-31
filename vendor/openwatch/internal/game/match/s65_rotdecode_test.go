// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
)

// Lijiang's spawn-door leaf (door 0x1D0E, opening clip 0x0C80...11) turns about one axis of its own: the stock client's frame of it
// (800008DD:137, the +0x300 memo dumped by OW174_MOVEDUMP, s62 run 20261107-225020) keeps its hinge row at exactly 0.707107, 0,
// -0.707107 on every frame of the swing. So the clip's rotation keys read their centre (0x4000 / 0x8000) as exactly 0: no
// component of any bone's turn is within 1e-4 of 0 without being 0 (the old v/32767*2-1 read left 2.16e-5 there).
func TestS65DoorClipTurnsKeepTheirZeroComponentsExact(t *testing.T) {
	t.Parallel()
	graphs := gamedatatest.Graphs(t)
	const door, opening = guidname.EntitySpawnDoorLeafA, guidname.AnimDoorOpenClip
	clip, linked := graphs.ClipOf(door, opening)
	if !linked {
		t.Skip("the door's clip is not in the data")
	}
	zeros := 0
	for k := 0; k <= 60; k++ {
		at := clip.Seconds * float64(k) / 60
		for bone, pose := range clip.Poses(at) {
			if !pose.HasRotation {
				continue
			}
			for i, v := range pose.Rotation {
				switch {
				case v == 0:
					zeros++
				case math.Abs(float64(v)) < 1e-4:
					t.Errorf("bone %d at %.3f s: component %d of its turn is %g, not 0", bone, at, i, v)
				}
			}
		}
	}
	if zeros == 0 {
		t.Error("no bone's turn has an exact 0 component: the leaf's hinge axis should keep two")
	}
}
