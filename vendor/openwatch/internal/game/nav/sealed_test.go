// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/nav"
)

// A search toward a goal in a box the way does not enter (a payload, a shut door) ends once no voxel nearer the goal is left to look
// at, with the way the search of the whole map ends with. Catches: a search that stops before it has the nearest voxel, or one that
// looks at the whole map again.
func TestASearchTowardASealedGoalEndsWithTheWholeSearchsWay(t *testing.T) {
	library := searchLibrary(t)
	for _, m := range searchMaps {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			g := library.NavigationNow(m.guid)
			if g == nil {
				t.Fatalf("no navigation for %s", m.name)
			}
			voxels := walkableVoxels(g, lcg(m.guid)+7, 13)
			asks, whole, ended := 0, 0, 0
			count := func(a, b [3]float32) bool { asks++; return false } // each voxel looked at beside a gap asks it
			for i := 0; i+1 < len(voxels); i++ {
				from, goal := voxels[i], voxels[i+1]
				to := goal.Point()
				half := []float32{0.6, 1.5, 2.5}[i%3]
				sealed := []nav.Box{{Low: [3]float32{to[0] - half, to[1] - 1, to[2] - 1.2}, High: [3]float32{to[0] + half, to[1] + 2, to[2] + 1.2}}}
				asks = 0
				want, wantOK := g.RefSearch(from, goal, to, 0.5, true, count, sealed)
				whole += asks
				asks = 0
				got, ok := g.Search(from, goal, to, 0.5, true, count, sealed)
				ended += asks
				if ok != wantOK || !reflect.DeepEqual(got, want) {
					t.Fatalf("%v to %v: %v %v, not %v %v", from, goal, got, ok, want, wantOK)
				}
			}
			t.Logf("%d gaps asked, the whole searches %d", ended, whole)
			if ended*10 > whole*9 {
				t.Errorf("the searches asked of %d gaps, the whole searches of %d: they do not end early", ended, whole)
			}
		})
	}
}
