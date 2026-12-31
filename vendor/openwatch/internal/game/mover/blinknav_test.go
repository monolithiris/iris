// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/testutil"
)

// gamePathFile is the repository's local/game_path.txt, or (a worktree has no local/) a file naming OW_CLIENT_EXE.
func gamePathFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt")
	if _, err := os.Stat(path); err == nil {
		return path
	}
	exe := os.Getenv("OW_CLIENT_EXE")
	if exe == "" {
		return path
	}
	path = filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(path, []byte(exe), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// practiceNavigation is the Practice Range's navigation grid, built from the install when the cache has none.
func practiceNavigation(t *testing.T) *nav.Grid {
	t.Helper()
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), gamePathFile(t), nil, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	grid := library.NavigationNow(guidname.MapPracticeRange)
	if grid == nil {
		t.Fatal("no navigation for the Practice Range")
	}
	return grid
}

type quiet struct{}

func (quiet) Infof(string, ...any) {}
func (quiet) Warnf(string, ...any) {}

// The blink's navigation fallback walks the map's navigation floor where the capsule's sweep stopped
// short: under a beam that stops the capsule and not the fallback's low rays, on the Practice Range's walkable floor
// (MEASURED: its navigation chunk), the blink lands further along than the landing alone put it, and the same blink without
// the navigation lands where the first three parts put it.
func TestTheBlinksNavigationFallbackWalksTheFloorUnderABeam(t *testing.T) {
	t.Parallel()
	gamedatatest.Game(t)
	grid := practiceNavigation(t)
	const practice = guidname.MapPracticeRange
	table, err := bots.LoadTable(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	// a hint point from which the floor walks 9 m straight along +x or -x, level
	var at [3]float64
	dir := 0.0
	for _, h := range table.Hints(practice) {
		for _, d := range []float64{1, -1} {
			p := [3]float32{float32(h.Place[0]), float32(h.Place[1]), float32(h.Place[2])}
			walk := grid.WalkFloor(p, [3]float32{p[0] + float32(9*d), p[1], p[2]})
			if math.Abs(float64(walk.Point[0]-p[0])) > 8.9 && math.Abs(float64(walk.Point[1]-p[1])) < 0.2 {
				at, dir = h.Place, d
				break
			}
		}
		if dir != 0 {
			break
		}
	}
	if dir == 0 {
		t.Skip("no hint point with 9 m of level floor along x")
	}
	const size = 60.0
	x, y, z := at[0], at[1], at[2]
	floor := []collision.Triangle9{{x - size, y, z - size, x - size, y, z + size, x + size, y, z + size}, {x - size, y, z - size, x + size, y, z + size, x + size, y, z - size}}
	// a beam 3 m ahead, from 1.2 m over the floor up: the capsule cannot pass under it, the fallback's rays at knee height can
	w, lo, hi := x+3*dir, y+1.2, y+size
	beam := []collision.Triangle9{
		{w, lo, z - size, w, hi, z + size, w, hi, z - size}, {w, lo, z - size, w, lo, z + size, w, hi, z + size},
		{w, lo, z - size, w, hi, z - size, w, hi, z + size}, {w, lo, z - size, w, hi, z + size, w, lo, z + size},
	}
	world := collision.NewWorld(append(floor, beam...), nil, nil, "beam", nil)
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	b := Blink{Distance: 7.5, Fallback: 1, DeadZone: 0.1, LiftGround: 1, DropGround: 1.5, LiftAir: 1, DropAir: 1}
	yaw := 16384
	if dir < 0 {
		yaw = -16384
	}
	land := func(g *nav.Grid) [3]float64 {
		m := ms.New(at, yaw, world, DefaultData(), 0)
		m.SetNavigation(g)
		got, _ := m.blinkTrace(b, 0, 0, [2]float64{dir, 0})
		return got
	}
	without, with := land(nil), land(grid)
	gone := func(p [3]float64) float64 { return (p[0] - x) * dir }
	if !(gone(without) < 3) {
		t.Fatalf("without the navigation the blink went %v m: the beam does not stop it", gone(without))
	}
	t.Logf("without %v m, with %v m", gone(without), gone(with))
	if !(gone(with) > gone(without)+2) {
		t.Errorf("with the navigation the blink went %v m, without %v m: the fallback did not walk the floor under the beam", gone(with), gone(without))
	}
}
