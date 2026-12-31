// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/testutil"
)

// Catches: a placeable whose definition has a statescript component and no initial graph left out of the running objects, so a
// graph launched on it (STUStatescriptActionPlayScript) finds no component: Uprising's hacks 0xD48 launch the capture 0xD56 on the
// terminals of definition 0x17B3 (tags 0x3D1, 0x36D, 0x36E), which never ran and the hacks never ended. It is still a marker (its
// tags and place) and no longer a static (it runs).
func TestAStaticWithAStatescriptComponentRunsWithNoGraph(t *testing.T) {
	table, err := LoadTable(testutil.DataDir(t), scripttest.Graphs(t), scripttest.Names())
	if err != nil {
		t.Fatal(err)
	}
	const terminal = 0x04000000000017B3
	count := func(list []Object) (n int) {
		for _, o := range list {
			if o.Definition == terminal {
				n++
			}
		}
		return n
	}
	objects := table.Objects(guidname.MapKingsRowArchives, guidname.ModeUprising)
	if n := count(objects); n != 3 {
		t.Errorf("%d terminals run, want 3", n)
	}
	for _, o := range objects {
		if o.Definition == terminal && len(o.Graphs) != 0 {
			t.Errorf("terminal %d runs graphs %v of its own", o.Placeable, o.Graphs)
		}
	}
	if n := count(table.Markers(guidname.MapKingsRowArchives, guidname.ModeUprising)); n != 3 {
		t.Errorf("%d terminals are markers, want 3", n)
	}
	if n := count(table.Statics(guidname.MapKingsRowArchives, guidname.ModeUprising)); n != 0 {
		t.Errorf("%d terminals are statics too", n)
	}
}
