// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/testutil"
)

// The Practice Range's door 480 plays its opening clip (2 s long) over 0.05 s on its StateAnim (graph 0xD32 n0: #15857 is set). The
// client's hull bodies follow the skeleton the StateAnim poses, not the alias of the collision animation state.
func TestADoorsHullsFollowTheClipItsStateAnimPlaysOverItsDuration(t *testing.T) {
	testutil.Alone(t)    // timing window for the door clip flakes under package load
	gamedatatest.Game(t) // the doors' clips are read from the install
	lib, err := installedLibrary(t)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchWith(t, practice([2]int{1, 1}), func(d *Deps) { d.Collision = lib })
	m := a.join(1, "Moira", 0)
	a.spawn(m)
	a.pick(m, Moira)
	checked := 0
	for tick := 0; tick < 30 && checked == 0; tick++ {
		a.run(0.016)
		for i := range a.m.solids {
			o := &a.m.solids[i]
			if o.slide == nil || o.runner == nil {
				continue
			}
			alias, elapsed, play, playing := nodes.PlayingClock(o.runner.Comp)
			if !playing || play <= 0 || elapsed < play+32 {
				continue
			}
			clip, linked := o.slide.clips.ClipOf(o.slide.definition, alias)
			if !linked || clip.Seconds*1000 <= float64(play)+1 {
				continue // a clip played at its own speed tells nothing
			}
			checked++
			low, high := o.low, o.high
			shapes := o.slide.library.ObjectShapesPosed(o.slide.definition, clip.Poses(clip.Seconds))
			if len(shapes) == 0 {
				t.Fatalf("solid %d: the model has no shapes", i)
			}
			probe := *o
			probe.shapes = shapes
			probe.buildAt(o.at, o.rotation, i)
			for k := 0; k < 3; k++ {
				if d := low[k] - probe.low[k]; d > 0.01 || d < -0.01 {
					t.Errorf("solid %d, %d ms into a clip played over %d ms: box low %v, the clip's last pose has %v", i, elapsed, play, low, probe.low)
					break
				}
				if d := high[k] - probe.high[k]; d > 0.01 || d < -0.01 {
					t.Errorf("solid %d, %d ms into a clip played over %d ms: box high %v, the clip's last pose has %v", i, elapsed, play, high, probe.high)
					break
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no door played a clip faster than its length within 0.48 s of the pick")
	}
}
