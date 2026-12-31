// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
	"openwatch/internal/testutil"
)

// The navigation golden for the client's port (OpenWatchClient ow-world nav.rs): per map, the parse summary (cells, blobs,
// every cell's key and blob, voxel counts of a few whole cells) and queries (voxel of, walkable, free volume, locate, floor
// walks) the client must answer the same, bit for bit. Written to $OW_NAV_GOLDEN/nav_golden.json when that is set.

type goldenCell struct {
	Key  uint32 `json:"key"`
	Blob int    `json:"blob"`
}

type goldenCount struct {
	Key      uint32 `json:"key"`
	Walkable int    `json:"walkable"`
	Free     int    `json:"free"`
}

type goldenLocate struct {
	P        [3]float32 `json:"p"`
	Voxel    [3]int     `json:"voxel"`
	Walkable bool       `json:"walkable"`
	Free     bool       `json:"free"`
	Floor    [3]int     `json:"floor"`
	FloorOK  bool       `json:"floor_ok"`
	Locate   [3]int     `json:"locate"`
	LocateOK bool       `json:"locate_ok"`
	Point    [3]float32 `json:"point"`
}

type goldenWalk struct {
	Start  [3]float32   `json:"start"`
	End    [3]float32   `json:"end"`
	Point  [3]float32   `json:"point"`
	T      float32      `json:"t"`
	Points [][3]float32 `json:"points"`
}

type goldenMap struct {
	Map       uint64         `json:"map"`
	Blobs     int            `json:"blobs"`
	BlobBytes int            `json:"blob_bytes"`
	Cells     []goldenCell   `json:"cells"`
	Counts    []goldenCount  `json:"counts"`
	Locates   []goldenLocate `json:"locates"`
	Walks     []goldenWalk   `json:"walks"`
}

func gamePath(t *testing.T) string {
	t.Helper()
	path := filepath.Join(gamedatatest.RepoRoot(t), "local", "game_path.txt")
	if _, err := os.Stat(path); err == nil {
		return path
	}
	exe := os.Getenv("OW_CLIENT_EXE")
	if exe == "" {
		t.Skip("no install (OW_CLIENT_EXE)")
	}
	path = filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(path, []byte(exe), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

type quiet struct{}

func (quiet) Infof(string, ...any) {}
func (quiet) Warnf(string, ...any) {}

// lcg is the golden's deterministic choice of places.
type lcg uint64

func (l *lcg) next() uint32 {
	*l = *l*6364136223846793005 + 1442695040888963407
	return uint32(*l >> 33)
}

func (l *lcg) unit() float32 { return float32(l.next()&0xFFFFFF) / float32(1<<24) }

func vox(v nav.Voxel) [3]int { return [3]int{v.X, v.Y, v.Z} }

func goldenOf(g *nav.Grid, m uint64) goldenMap {
	out := goldenMap{Map: m}
	out.Blobs, out.BlobBytes = g.BlobStats()
	cells := g.Cells()
	for _, c := range cells {
		out.Cells = append(out.Cells, goldenCell{c.Key, nav.CellBlob(c)})
	}
	base := func(c *nav.Cell) nav.Voxel {
		return nav.VoxelOf([3]float32{c.Min[0] + 0.1, c.Min[1] + 0.1, c.Min[2] + 0.1})
	}
	// Whole cells counted voxel by voxel: three spread over the list.
	for _, i := range []int{0, len(cells) / 2, len(cells) - 1} {
		c, b := cells[i], base(cells[i])
		n := goldenCount{Key: c.Key}
		for x := 0; x < 64; x++ {
			for y := 0; y < 64; y++ {
				for z := 0; z < 64; z++ {
					v := nav.Voxel{X: b.X + x, Y: b.Y + y, Z: b.Z + z}
					if g.Walkable(v) {
						n.Walkable++
					}
					if g.InVolume(v) {
						n.Free++
					}
				}
			}
		}
		out.Counts = append(out.Counts, n)
	}
	r := lcg(m)
	stride := max(len(cells)/48, 1)
	for i := 0; i < len(cells); i += stride {
		c := cells[i]
		for range 4 {
			// A column of the cell scanned for its first walkable voxel: the walk's start stands on it.
			b := base(c)
			col := nav.Voxel{X: b.X + int(r.next()%64), Y: b.Y, Z: b.Z + int(r.next()%64)}
			found := false
			for y := 0; y < 64 && !found; y++ {
				if v := (nav.Voxel{X: col.X, Y: col.Y + y, Z: col.Z}); g.Walkable(v) {
					col, found = v, true
				}
			}
			p := col.Point()
			if !found {
				p = [3]float32{c.Min[0] + 16*r.unit(), c.Min[1] + 22*r.unit(), c.Min[2] + 16*r.unit()}
			}
			p[0] += 0.24 * (r.unit() - 0.5)
			p[2] += 0.24 * (r.unit() - 0.5)
			p[1] += 0.6 * (r.unit() - 0.3)
			v := nav.VoxelOf(p)
			fl, flOK := g.LocateFloor(p)
			lo, loOK := g.Locate(p)
			out.Locates = append(out.Locates, goldenLocate{P: p, Voxel: vox(v), Walkable: g.Walkable(v), Free: g.InVolume(v),
				Floor: vox(fl), FloorOK: flOK, Locate: vox(lo), LocateOK: loOK, Point: v.Point()})
			end := [3]float32{p[0] + 20*(r.unit()-0.5), p[1] + 2*(r.unit()-0.5), p[2] + 20*(r.unit()-0.5)}
			w := g.WalkFloor(p, end)
			out.Walks = append(out.Walks, goldenWalk{Start: p, End: end, Point: w.Point, T: w.T, Points: w.Points})
		}
	}
	return out
}

func TestDumpNavigationGolden(t *testing.T) {
	library, err := collision.NewLibrary(testutil.DataDir(t), t.TempDir(), gamePath(t), nil, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	var maps []goldenMap
	for _, m := range []uint64{guidname.MapPracticeRange, guidname.MapKingsRow} {
		g := library.NavigationNow(m)
		if g == nil {
			t.Fatalf("no navigation for map %X", m)
		}
		gm := goldenOf(g, m)
		walked := 0
		for _, w := range gm.Walks {
			if len(w.Points) > 1 {
				walked++
			}
		}
		t.Logf("map %X: %d cells, %d blobs (%d bytes), %d walks (%d stepped)", m, len(gm.Cells), gm.Blobs, gm.BlobBytes, len(gm.Walks), walked)
		maps = append(maps, gm)
	}
	dir := os.Getenv("OW_NAV_GOLDEN")
	if dir == "" {
		return
	}
	raw, err := json.Marshal(map[string]any{"maps": maps})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nav_golden.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}
