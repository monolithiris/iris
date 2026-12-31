// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/rayfilter"
)

// hullWalls is a map of walls across the z axis, each stopping only the categories of its mask (as the cache's triangles do).
type hullWalls []struct {
	z    float64
	mask int
}

func (w hullWalls) RayHit(origin, direction [3]float64, length float64, category int, _ func(collision.TriInfo) bool) (float64, collision.TriInfo, bool) {
	best, found := 0.0, false
	for _, wall := range w {
		if wall.mask&category == 0 || direction[2] == 0 {
			continue
		}
		if t := (wall.z - origin[2]) / direction[2]; t >= 0 && t <= length && (!found || t < best) {
			best, found = t, true
		}
	}
	return best, collision.TriInfo{}, found
}

// sweepArena gives each cast filter asset the sweep category of a table of two assets (SweepCategorizer).
type sweepArena struct {
	Arena
	table *rayfilter.Table
}

func (a sweepArena) SweepCategory(filter uint64) int { return int(a.table.SweepCategory(filter)) }

// Catches: one fixed hull for every projectile's world sweep. The client's sweep query carries the volley's cast filter
// and casts in its folded m_category, the STUDominoFlags default 0x1FDF when the asset leaves it out
// . The walls: a team proxy face at 1 m (Practice Range's z 13.861 that Sombra's Translocator copy turned back at,
// sb8 run 20261101-020522), a Shots-only face at 2 m. 4a8ee5cb (Shots) met the default's and the 0x1F9F asset's sweep at 2 / 2
// m; sb8 (Mover) let the 0x1FDF asset's sweep fly through the Shots-only face.
func TestAProjectileSweepsTheMapInItsVolleysFilterCategory(t *testing.T) {
	t.Parallel()
	table, err := rayfilter.Parse([]byte(`{
		"0x0690000000000002": {"entities": 1, "layers": 4, "include": [1,1,1,1,1,0,1,1,1,1,1,1,1], "category": null},
		"0x06900000000000F2": {"entities": 1, "layers": 20, "include": [1,1,1,1,1,0,1,1,1,1,1,1,1], "category": [1,1,1,1,0,0,1,1,1,1,1,1,1]},
		"0x069000000000002A": {"entities": 1, "layers": 20, "include": [1,1,1,1,1,0,1,1,1,1,1,1,1], "category": null},
		"0x0690000000000113": {"entities": 1, "layers": 0, "include": [1,1,1,1,1,0,1,1,1,1,1,1,1], "category": [1,1,1,1,0,0,1,1,1,1,1,1,1]},
		"0x0690000000000130": {"entities": 1, "layers": 4, "include": [1,1,1,1,1,0,1,1,1,1,1,1,1], "category": [1,1,1,1,0,0,1,1,1,1,1,1,1]},
		"0x069000000000012A": {"entities": 1, "layers": 21, "include": [1,1,1,1,1,0,1,1,1,1,1,1,1], "category": [1,1,1,1,1,0,1,1,1,1,1,1,1]}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := &Combat{}
	c.cfg.Arena = sweepArena{table: table}
	mover := hullWalls{{z: 1, mask: collision.Mover}, {z: 2, mask: collision.Shots}}
	shots := hullWalls{{z: 2, mask: collision.Shots}}
	for _, k := range []struct {
		name          string
		filter        uint64
		category      int
		moverAt       float64
		meetsShotOnly bool
	}{{"default 0x...02 (layers 0x04: Pharah's rocket flies through the proxy face, pj3 row 20261101-031620)", guidname.FilterDefaultShot, 0x40, 2, true},
		{"0x1F9F (no Shots bit, but 0x80 that the detailed hull's triangles carry: rayfilter.ShotsHullBits), layers 0x14 (the layers of 0x...2A, which the Blizzard measured)", guidname.FilterPetCast, 0x40, 2, true},
		{"0x...2A (no m_category, layers 0x14: Blizzard copy through the proxy face to the Shots face, 2026-12-02)", guidname.FilterThrown, 0x40, 2, true},
		{"0x...113 (beacon, 0x1F9F, layers 0: turns back at the proxy face, pj3 row 20261101-031610)", guidname.FilterTranslocator113, 0x58, 1, true},
		{"0x...130 (Torbjorn's turret throw, 0x1F9F, layers 0x04: lands on the floor, fx1a)", guidname.FilterTurretPlacement, 0x40, 2, true},
		{"0x1FDF, layers 0x15", guidname.FilterHalt, 0x58, 1, true}, {"not in the table", guidname.FilterHitscan, 0x1FDF, 1, true}} {
		category := c.sweepCategory(k.filter)
		if category != k.category {
			t.Errorf("%s: sweeps in %#x, want %#x", k.name, category, k.category)
		}
		if d, _, ok := RayWorldHit(mover, Vec{0, 0, 0}, Vec{0, 0, 1}, 5, category); !ok || d != k.moverAt {
			t.Errorf("%s: met %v at %.2f, want the team proxy face at %.0f", k.name, ok, d, k.moverAt)
		}
		if _, _, ok := RayWorldHit(shots, Vec{0, 0, 0}, Vec{0, 0, 1}, 5, category); ok != k.meetsShotOnly {
			t.Errorf("%s: meets a Shots-only face %v, want %v", k.name, ok, k.meetsShotOnly)
		}
	}
	if got := (&Combat{}).sweepCategory(guidname.FilterDefaultShot); got != rayfilter.DefaultFlags {
		t.Errorf("an arena without the table sweeps in %#x, want %#x", got, rayfilter.DefaultFlags)
	}
}
