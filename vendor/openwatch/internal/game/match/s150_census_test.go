// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"os"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/guid"
)

// census (s150, a probe: S150_CENSUS=1): every hosted map/mode's lowest spawn point against the map record's barred height.
func TestS150CensusSpawnsVsBarredHeight(t *testing.T) {
	if os.Getenv("S150_CENSUS") == "" {
		t.Skip("S150_CENSUS unset")
	}
	deps := testDeps(t)
	for _, c := range deps.Maps.Catalog() {
		g, err := guid.Parse(c.GUID)
		if err != nil {
			continue
		}
		h := deps.Graphs.BarredHeight(g)
		low := math.Inf(1)
		n := 0
		for _, mode := range deps.Maps.Modes(g) {
			for _, ffa := range []bool{false, true} {
				gm, ok := deps.Maps.Find(g, mode, "", ffa, nil)
				if !ok {
					continue
				}
				for _, s := range gm.Spawns {
					low = math.Min(low, s.Position[1])
					n++
				}
			}
		}
		mark := ""
		if low < h {
			mark = "  <<< SPAWN UNDER BARRED"
		}
		fmt.Printf("CENSUS %s %-40s barred %8.2f lowest spawn %8.2f (%d)%s\n", c.GUID, c.Name, h, low, n, mark)
	}
}

// census (s150, a probe: S150_CENSUS=1, ~6 min with OW_COLLISION_CACHE): the walkable floors joined to each map's spawns whose body middle (feet + 0.9) is under the
// map record's barred height, and how many of them no damage area or out-of-world solid covers.
func TestS150CensusFloorsUnderBarredHeight(t *testing.T) {
	if os.Getenv("S150_CENSUS") == "" {
		t.Skip("S150_CENSUS unset")
	}
	deps := testDeps(t)
	library := simLibrary(t, deps)
	for _, c := range deps.Maps.Catalog() {
		g, err := guid.Parse(c.GUID)
		if err != nil {
			continue
		}
		h := deps.Graphs.BarredHeight(g)
		modes := deps.Maps.Modes(g)
		if len(modes) == 0 {
			continue
		}
		var gm catalog.GameMap
		found := false
		for _, mode := range modes {
			for _, ffa := range []bool{false, true} {
				if x, ok := deps.Maps.Find(g, mode, "", ffa, nil); ok && len(x.Spawns) > 0 {
					gm, found = x, true
				}
			}
		}
		if !found {
			continue
		}
		mode := gm.ModeGUID
		w := library.WorldFor(g, gm.Name, false, &mode)
		grid := library.NavigationNow(g)
		if w == nil || grid == nil {
			fmt.Printf("FLOORS %s %-36s no collision/nav in the cache\n", c.GUID, c.Name)
			continue
		}
		vols := deps.Objects.KillVolumes(g, gm.ModeGUID)
		seen := map[[3]int]bool{}
		total, under, bare := 0, 0, 0
		low := math.Inf(1)
		var bareAt [3]float64
		for _, s := range gm.Spawns {
			for _, r := range grid.Flood([3]float32{float32(s.Position[0]), float32(s.Position[1]), float32(s.Position[2])}, 600, nil) {
				p := r.V.Point()
				k := [3]int{int(p[0]), int(p[1]), int(p[2])}
				if seen[k] {
					continue
				}
				seen[k] = true
				total++
				at := [3]float64{float64(p[0]), float64(p[1]), float64(p[2])}
				low = math.Min(low, at[1])
				if at[1]+0.9 >= h {
					continue
				}
				under++
				marked := false
				for _, v := range vols {
					if v.Inside(at) || v.Inside([3]float64{at[0], at[1] + 0.9, at[2]}) {
						marked = true
					}
				}
				if _, in := w.OutOfWorld(at); in {
					marked = true
				}
				if !marked {
					bare++
					bareAt = at
				}
			}
		}
		fmt.Printf("FLOORS %s %-36s barred %8.2f floors %6d lowest %8.2f under %5d unmarked %5d e.g. %v\n", c.GUID, c.Name, h, total, low, under, bare, bareAt)
	}
}
