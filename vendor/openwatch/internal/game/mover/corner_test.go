// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/roles"
)

// boxWorld is a 50 m floor with a box from low to high standing on it, its faces wound outward.
func boxWorld(low, high [3]float64) *collision.World {
	const size = 50.0
	tris := []collision.Triangle9{
		{-size, 0, -size, -size, 0, size, size, 0, size}, {-size, 0, -size, size, 0, size, size, 0, -size},
	}
	centre := [3]float64{(low[0] + high[0]) / 2, (low[1] + high[1]) / 2, (low[2] + high[2]) / 2}
	c := func(i int) [3]float64 { // corner i: bit 0 x, bit 1 y, bit 2 z
		p := low
		if i&1 != 0 {
			p[0] = high[0]
		}
		if i&2 != 0 {
			p[1] = high[1]
		}
		if i&4 != 0 {
			p[2] = high[2]
		}
		return p
	}
	add := func(a, b, d [3]float64) {
		e1 := [3]float64{b[0] - a[0], b[1] - a[1], b[2] - a[2]}
		e2 := [3]float64{d[0] - a[0], d[1] - a[1], d[2] - a[2]}
		n := [3]float64{e1[1]*e2[2] - e1[2]*e2[1], e1[2]*e2[0] - e1[0]*e2[2], e1[0]*e2[1] - e1[1]*e2[0]}
		out := [3]float64{a[0] - centre[0], a[1] - centre[1], a[2] - centre[2]}
		if n[0]*out[0]+n[1]*out[1]+n[2]*out[2] < 0 {
			b, d = d, b
		}
		tris = append(tris, collision.Triangle9{a[0], a[1], a[2], b[0], b[1], b[2], d[0], d[1], d[2]})
	}
	for _, f := range [][4]int{{0, 2, 6, 4}, {1, 3, 7, 5}, {0, 1, 3, 2}, {4, 5, 7, 6}, {2, 3, 7, 6}} {
		add(c(f[0]), c(f[1]), c(f[2]))
		add(c(f[0]), c(f[2]), c(f[3]))
	}
	return collision.NewWorld(tris, nil, nil, "box", nil)
}

// walkFrom runs a default body from start for 30 still ticks (it settles on the floor), then holds forward at yaw for ticks
// and gives where it stood after settling and where it ends.
func walkFrom(world *collision.World, start [3]float64, deg, ticks int) ([3]float64, [3]float64) {
	yaw := 65536 * deg / 360
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New(start, yaw, world, DefaultData(), 0x8)
	f := 1
	for ; f <= 30; f++ {
		m.Step(commands.Command{Frame: uint32(f), Follows: uint32(f - 1), Yaw: yaw, Subframe: commands.NoSubframe}, 1.0/60, f)
	}
	settled := m.Position
	for ; f <= 30+ticks; f++ {
		m.Step(commands.Command{Frame: uint32(f), Follows: uint32(f - 1), Forward: 127, Yaw: yaw, Subframe: commands.NoSubframe}, 1.0/60, f)
	}
	return settled, m.Position
}

// The character move projects the step out of each contact's plane
// and the mover clips the velocity by the planes left: a body walking into a
// convex corner of a 1.8 m box is pushed round it and goes on along the face; it never stops there.
func TestAWalkIntoAConvexCornerSlidesRoundIt(t *testing.T) {
	t.Parallel()
	world := boxWorld([3]float64{1, 0, 0}, [3]float64{3, 1.8, 2}) // x 1..3, z 0..2; the body (radius 0.5) walks +z (yaw 0) toward it
	for _, sc := range []struct {
		name  string
		start [3]float64
		deg   int
		want  [3]float64 // where the body ends after 2 s (x, z)
	}{
		{"glance at the corner", [3]float64{0.6, 0, -3}, 0, [3]float64{0.495, 0, 7.932}},    // pushed out to the -x face's skin and on
		{"10 deg into the corner", [3]float64{0.3, 0, -3}, 10, [3]float64{1.430, 0, 7.412}}, // round the corner, along the face, past it
		{"30 deg into the face", [3]float64{-0.5, 0, -3}, 30, [3]float64{4.967, 0, 2.385}},  // along the -z face, round the far corner
		{"45 deg into the face", [3]float64{-1, 0, -3}, 45, [3]float64{6.886, 0, 3.172}},
	} {
		_, end := walkFrom(world, sc.start, sc.deg, 120)
		if math.Abs(end[0]-sc.want[0]) > 0.05 || math.Abs(end[2]-sc.want[2]) > 0.05 {
			t.Errorf("%s: ended at %.3f %.3f, want %.3f %.3f (slid round the corner)", sc.name, end[0], end[2], sc.want[0], sc.want[2])
		}
	}
}

// Busan Control round 2 (cb1's stall at 20.9, 13, -122.5 beside a 1.8 m obstacle): from the stall spot a walk slides along
// the obstacle in every direction but up its steep top (ground 13.5 -> 14.8, over the 45 deg slope: climbs and slides back);
// south of it the body stops in a concave pocket (a wall at x 22.56, z -125.5..-123.6). Both are what the client's own
// projection gives; the stall was the harness path, not the mover (cb1 b93d1e68). Needs SP2_COLDIR with 07E2.col.
func TestBusanStallCornerSlidesExceptIntoThePocket(t *testing.T) {
	t.Parallel()
	world, err := collision.LoadWorld(filepath.Join(os.Getenv("SP2_COLDIR"), "07E2.col"), nil)
	if err != nil {
		t.Skip(err)
	}
	stall := [3]float64{20.9, 13.0, -122.5}
	for _, deg := range []int{0, 30, 60, 90, 180, 270} {
		settled, end := walkFrom(world, stall, deg, 60)
		if d := math.Hypot(end[0]-settled[0], end[2]-settled[2]); d < 2 {
			t.Errorf("from the stall at %d deg the body moved %.2f m in 1 s, want >= 2 (slides along the obstacle)", deg, d)
		}
	}
	_, end := walkFrom(world, [3]float64{20.9, 13.0, -124.5}, 90, 60)
	if math.Abs(end[0]-22.06) > 0.05 || math.Abs(end[2]-(-124.5)) > 0.05 {
		t.Errorf("into the pocket the body ended at %.2f %.2f, want 22.06 -124.50 (stopped by the wall)", end[0], end[2])
	}
}
