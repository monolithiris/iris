// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/testutil"
)

// The tutorial's markers are read from the install, not from an extracted list: the guide's spawn (tag 0x16D) and the blinks of
// 0B55 (0x1A9, 0x1E5, 0x1BF) on map 0x661 are tagged placeables that run nothing.
// Catches: a marker missing from the install read, so a graph that finds a place by its tag (the tutorial's dashes) finds none.
// Oracle: main's extracted data/map_markers_174.json (PR #82): the spawn tag 0x16D stands at (0, 0, -5.3).
func TestTheTutorialMarkersAreReadFromTheInstall(t *testing.T) {
	table, err := LoadTable(testutil.DataDir(t), scripttest.Graphs(t), scripttest.Names())
	if err != nil {
		t.Fatal(err)
	}
	const tutorial = guidname.MapTutorial
	markers := table.Markers(tutorial, 0)
	if len(markers) == 0 {
		t.Fatalf("no markers on map %X", uint64(tutorial))
	}
	at := map[uint64][3]float64{}
	for _, o := range markers {
		if len(o.Tags) == 0 {
			t.Errorf("marker %X carries no tag", o.Placeable)
		}
		for _, tag := range o.Tags {
			at[tag] = o.Position
		}
	}
	for _, tag := range []uint64{guidname.TagTutorialGuideSpawn, guidname.TagTutorialGuideBlink1, guidname.TagTutorialGuideBlink2, guidname.TagTutorialGuideBlink3} {
		if _, ok := at[tag]; !ok {
			t.Errorf("no marker carries tag %X", tag)
		}
	}
	spawn := at[guidname.TagTutorialGuideSpawn]
	want := [3]float64{0, 0, -5.3}
	for i := range want {
		if math.Abs(spawn[i]-want[i]) > 0.05 {
			t.Errorf("the guide's spawn marker stands at %v, want %v", spawn, want)
			break
		}
	}
}
