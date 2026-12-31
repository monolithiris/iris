// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision_test

import (
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
	"openwatch/internal/testutil"
)

// A map's navigation is built from the install into its packed file beside the collision and read back: the Practice Range's
// AI hint points stand on its walkable set, the voxel over their ground's being walkable and the two over that not (MEASURED,
// the install's chunk 0x0DD0001200000688: 208 cells).
func TestTheRangesNavigationIsPackedAndItsHintPointsStandOnWalkableVoxels(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// the game path file names the install castest found: the gate's export and a worktree have no local/game_path.txt
	gamePath := filepath.Join(dir, "game_path.txt")
	if err := os.WriteFile(gamePath, []byte(gamedatatest.Game(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, gamePath, nil, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const practice = guidname.MapPracticeRange
	grid := library.NavigationNow(practice)
	if grid == nil {
		t.Fatal("no navigation for the Practice Range")
	}
	if _, err := os.Stat(library.NavigationPath(practice)); err != nil {
		t.Fatalf("no packed file: %v", err)
	}
	if n := len(grid.Cells()); n != 208 {
		t.Errorf("%d cells, want 208", n)
	}
	table, err := bots.LoadTable(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	hints := table.Maps["0x0800000000000688"].Hints
	if len(hints) == 0 {
		t.Fatal("no hint points")
	}
	on := 0
	for name, h := range hints {
		v := nav.VoxelOf([3]float32{float32(h[0]), float32(h[1]) + 0.05, float32(h[2])})
		up := func(dy int) bool { return grid.Walkable(nav.Voxel{X: v.X, Y: v.Y + dy, Z: v.Z}) }
		if !up(0) && up(1) && !up(2) && !up(3) {
			on++
		} else {
			t.Logf("hint %s at %v: walkable 0..3 above its ground's voxel: %v %v %v %v", name, h, up(0), up(1), up(2), up(3))
		}
	}
	if on < len(hints)*9/10 {
		t.Fatalf("%d of %d hint points stand on a walkable voxel", on, len(hints))
	}
}

// Catches: the Vs AI maps whose first objective stands more than nav.NearXZ from any walkable voxel: every way to it failed in no time
// and the bots walked straight at it, into their spawn room's wall (Hollywood, MEASURED: 11 of 11 bots; Numbani and Volskaya alike).
func TestAWayReachesAnObjectiveOffTheWalkableSet(t *testing.T) {
	t.Parallel()
	exe := gamedatatest.Game(t)
	path := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(path, []byte(exe), 0o644); err != nil {
		t.Fatal(err)
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), path, nil, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	const hollywood = guidname.MapHollywood
	grid := library.NavigationNow(hollywood)
	if grid == nil {
		t.Fatal("no navigation for Hollywood")
	}
	from, goal := [3]float32{-22.2, 2.0, 77.3}, [3]float32{-24.5, 6.4, -1.4}
	if _, near := grid.Nearest(goal); near {
		t.Fatal("the objective stands within Nearest now: pick another that does not")
	}
	way, ok := grid.Toward(from, goal, 0.5)
	if !ok {
		t.Fatal("no way from the spawn room to the objective")
	}
	end := way[len(way)-1]
	dx, dz := float64(end[0]-goal[0]), float64(end[2]-goal[2])
	if d := dx*dx + dz*dz; d > 14*14 {
		t.Errorf("the way of %d points ends at %v, %.0f m^2 from %v", len(way), end, d, goal)
	}
}

// Catches: a way through a door the mode has not opened: the walkable set runs through it, the bots pressed against it for as long as
// it stayed shut (Hollywood's door at (-1.3, -83.6), MEASURED). With the door's box the way goes round it or stops short of it, and
// without it, as when the door opens, the way goes through again: what a way fell short of is not kept for the open door.
func TestAWayDoesNotGoThroughAShutDoor(t *testing.T) {
	t.Parallel()
	exe := gamedatatest.Game(t)
	path := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(path, []byte(exe), 0o644); err != nil {
		t.Fatal(err)
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), path, nil, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	grid := library.NavigationNow(guidname.MapHollywood)
	if grid == nil {
		t.Fatal("no navigation for Hollywood")
	}
	from, to := [3]float32{-1.3, 1.6, -89}, [3]float32{-1.3, 1.6, -78}
	door := nav.Box{Low: [3]float32{-6, 0, -84.5}, High: [3]float32{3.5, 9, -83}}
	crosses := func(way [][3]float32) bool {
		at := from
		for _, p := range way {
			for s := float32(0); s <= 1; s += 0.02 {
				x, z := at[0]+(p[0]-at[0])*s, at[2]+(p[2]-at[2])*s
				if x >= door.Low[0] && x <= door.High[0] && z >= door.Low[2] && z <= door.High[2] {
					return true
				}
			}
			at = p
		}
		return false
	}
	shut, ok := grid.TowardAround(from, to, 0.5, nil, []nav.Box{door})
	if !ok {
		t.Fatal("no way at all with the door shut")
	}
	if crosses(shut) {
		t.Errorf("the way goes through the shut door: %v", shut)
	}
	open, ok := grid.TowardAround(from, to, 0.5, nil, nil)
	if !ok {
		t.Fatal("no way with the door open")
	}
	if end := open[len(open)-1]; end != to {
		t.Errorf("with the door open the way ends at %v, want %v", end, to)
	}
	if !crosses(open) {
		t.Errorf("with the door open the way does not go through its doorway: %v", open)
	}
}
