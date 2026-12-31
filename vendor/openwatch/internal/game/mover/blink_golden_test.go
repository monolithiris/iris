// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/testutil"
)

// The blink golden for the client's port of the search (ow-world mover_blink.rs): Tracer's Blink (graph 0x24 n3, the action
// STUStatescriptActionBlink's settings as the evaluator fills the controller) on stand-in worlds and a piece of the Practice Range,
// the navigation's floor walks of each search recorded call by call (the client replays them while its grid port is open).
// OW_MOVER_GOLDEN=<dir> writes mover_blink_golden.json there; OW_BLINK_MAP names the Practice Range's collision cache (0688.col).

// blinkFields are the action's config vars the controller holds (cfg +0..+0x1C) and the override point.
var blinkFields = []string{stuname.M_distance, stuname.M_pathingPreference, stuname.M_throttleThreshold, stuname.M_ground_MaxRise, stuname.M_ground_MaxDrop, stuname.M_air_MaxRise, stuname.M_air_MaxDrop}

// blinkNode is the Blink settings of a dash action node of the game data, with its record.
func blinkNode(t *testing.T, index, pos int) (Blink, nodeRecord) {
	t.Helper()
	r := loadNode(t, index, pos, blinkFields...)
	return Blink{Distance: r.num(stuname.M_distance, 0), Fallback: r.num(stuname.M_pathingPreference, 0), DeadZone: r.num(stuname.M_throttleThreshold, 0),
		LiftGround: r.num(stuname.M_ground_MaxRise, 0), DropGround: r.num(stuname.M_ground_MaxDrop, 0), LiftAir: r.num(stuname.M_air_MaxRise, 0),
		DropAir: r.num(stuname.M_air_MaxDrop, 0)}, r
}

// navCall is one WalkFloor of a search.
type navCall struct {
	Start  [3]float32   `json:"start"`
	End    [3]float32   `json:"end"`
	Point  [3]float32   `json:"point"`
	Points [][3]float32 `json:"points"`
}

type recordingNav struct {
	g     *nav.Grid
	calls []navCall
}

func (r *recordingNav) WalkFloor(start, end [3]float32) nav.FloorWalk {
	w := r.g.WalkFloor(start, end)
	r.calls = append(r.calls, navCall{Start: start, End: end, Point: w.Point, Points: append([][3]float32{}, w.Points...)})
	return w
}

type blinkScenario struct {
	Name      string                `json:"name"`
	Triangles []collision.Triangle9 `json:"triangles"`
	Masks     []uint16              `json:"masks,omitempty"`
	World     string                `json:"world,omitempty"` // the triangles are those of the scenario of this name
	Surfaces  []uint16              `json:"surfaces,omitempty"`
	Category  int                   `json:"category"`
	Start     [3]float64            `json:"start"`
	Yaw       int                   `json:"yaw"`
	Axes      [2]float64            `json:"axes"`
	Right     int                   `json:"right"`
	Forward   int                   `json:"forward"`
	Airborne  bool                  `json:"airborne"`
	Blink     map[string]float64    `json:"blink"`
	Node      nodeRecord            `json:"node"`
	HasNav    bool                  `json:"has_nav"`
	Nav       []navCall             `json:"nav"`
	Out       [3]float64            `json:"out"`
	Ok        bool                  `json:"ok"`
}

func TestDumpBlinkGolden(t *testing.T) {
	dir := os.Getenv("OW_MOVER_GOLDEN")
	if dir == "" {
		t.Skip("OW_MOVER_GOLDEN not set")
	}
	b, node := blinkNode(t, 0x24, 3)
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	rs := ms.rules.blink
	data := DefaultData()
	var scenarios []blinkScenario
	run := func(sc blinkScenario, w *collision.World, g *nav.Grid) {
		m := ms.New(sc.Start, sc.Yaw, w, data, sc.Category)
		var rec *recordingNav
		if g != nil {
			rec = &recordingNav{g: g}
			m.nav = rec
		}
		if sc.Airborne {
			m.flags |= m.r.inAir
		}
		sc.Out, sc.Ok = m.blinkTrace(b, sc.Right, sc.Forward, sc.Axes)
		sc.Blink = map[string]float64{"distance": b.Distance, "fallback": b.Fallback, "dead_zone": b.DeadZone,
			"lift_ground": b.LiftGround, "drop_ground": b.DropGround, "lift_air": b.LiftAir, "drop_air": b.DropAir}
		sc.Node = node
		if rec != nil {
			sc.HasNav, sc.Nav = true, rec.calls
		}
		t.Logf("%s: from %v to %v (%v), %d floor walks", sc.Name, sc.Start, sc.Out, sc.Ok, len(sc.Nav))
		scenarios = append(scenarios, sc)
	}
	const size = 50.0
	floor := []collision.Triangle9{{-size, 0, -size, -size, 0, size, size, 0, size}, {-size, 0, -size, size, 0, size, size, 0, -size}}
	wall := func(x float64) []collision.Triangle9 {
		return []collision.Triangle9{{x, 0, -size, x, size, size, x, size, -size}, {x, 0, -size, x, 0, size, x, size, size}}
	}
	// a floor ending at x = 4 with another 'drop' under it beyond
	ledge := func(drop float64) []collision.Triangle9 {
		return []collision.Triangle9{{-size, 0, -size, -size, 0, size, 4, 0, size}, {-size, 0, -size, 4, 0, size, 4, 0, -size},
			{4, -drop, -size, 4, -drop, size, size, -drop, size}, {4, -drop, -size, size, -drop, size, size, -drop, -size},
			{4, 0, -size, 4, -drop, size, 4, 0, size}, {4, 0, -size, 4, -drop, -size, 4, -drop, size}}
	}
	ahead := [2]float64{1, 0}
	stand := func(name string, tris []collision.Triangle9) blinkScenario {
		return blinkScenario{Name: name, Triangles: tris, Yaw: 16384, Axes: ahead, Category: collision.Team0}
	}
	world := func(sc blinkScenario) *collision.World {
		return collision.NewWorld(sc.Triangles, sc.Masks, sc.Surfaces, sc.Name, nil)
	}
	for _, sc := range []blinkScenario{
		stand("open_floor", floor),
		stand("into_wall", append(append([]collision.Triangle9{}, floor...), wall(5)...)),
		stand("off_ledge_low", ledge(0.3)),
		stand("off_ledge_deep", ledge(4)),
	} {
		run(sc, world(sc), nil)
	}
	side := stand("open_floor_right", floor)
	side.Right = 127
	run(side, world(side), nil)
	air := stand("off_ledge_air", ledge(1))
	air.Start, air.Airborne = [3]float64{0, 0.5, 0}, true
	run(air, world(air), nil)

	// the Practice Range: a hint point with level floor ahead, the beam under which the navigation walks, and the map itself
	grid := practiceNavigation(t)
	const practice = guidname.MapPracticeRange
	table, err := bots.LoadTable(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	var at [3]float64
	way := 0.0
	for _, h := range table.Hints(practice) {
		for _, d := range []float64{1, -1} {
			p := [3]float32{float32(h.Place[0]), float32(h.Place[1]), float32(h.Place[2])}
			walk := grid.WalkFloor(p, [3]float32{p[0] + float32(9*d), p[1], p[2]})
			if math.Abs(float64(walk.Point[0]-p[0])) > 8.9 && math.Abs(float64(walk.Point[1]-p[1])) < 0.2 {
				at, way = h.Place, d
				break
			}
		}
		if way != 0 {
			break
		}
	}
	if way == 0 {
		t.Fatal("no hint point with 9 m of level floor along x")
	}
	yaw := 16384
	if way < 0 {
		yaw = -16384
	}
	x, y, z := at[0], at[1], at[2]
	const big = 60.0
	w, lo, hi := x+3*way, y+1.2, y+big
	beam := blinkScenario{Name: "under_beam_nav", Start: at, Yaw: yaw, Category: collision.Team0, Axes: [2]float64{way, 0}, Triangles: []collision.Triangle9{
		{x - big, y, z - big, x - big, y, z + big, x + big, y, z + big}, {x - big, y, z - big, x + big, y, z + big, x + big, y, z - big},
		{w, lo, z - big, w, hi, z + big, w, hi, z - big}, {w, lo, z - big, w, lo, z + big, w, hi, z + big},
		{w, lo, z - big, w, hi, z - big, w, hi, z + big}, {w, lo, z - big, w, hi, z + big, w, lo, z + big}}}
	run(beam, world(beam), grid)
	noNav := beam
	noNav.Name = "under_beam_no_nav"
	run(noNav, world(noNav), nil)

	if path := os.Getenv("OW_BLINK_MAP"); path != "" {
		blob, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		cache, err := collision.Unpack(blob)
		if err != nil {
			t.Fatal(err)
		}
		all, masks, surfaces := cache.ProbeTriangles(nil)
		const half = 11.0
		pr := blinkScenario{Name: "practice_range", Start: at, Yaw: yaw, Axes: [2]float64{way, 0}, Category: collision.Team0}
		for n, tr := range all {
			loX, hiX := min(tr[0], tr[3], tr[6]), max(tr[0], tr[3], tr[6])
			loY, hiY := min(tr[1], tr[4], tr[7]), max(tr[1], tr[4], tr[7])
			loZ, hiZ := min(tr[2], tr[5], tr[8]), max(tr[2], tr[5], tr[8])
			if hiX < x-half || loX > x+half || hiZ < z-half || loZ > z+half || hiY < y-half || loY > y+half {
				continue
			}
			pr.Triangles, pr.Masks, pr.Surfaces = append(pr.Triangles, tr), append(pr.Masks, masks[n]), append(pr.Surfaces, surfaces[n])
		}
		run(pr, world(pr), grid)
		prSide := pr
		prSide.Name, prSide.Right, prSide.World = "practice_range_right", 127, pr.Name
		prSide.Triangles, prSide.Masks, prSide.Surfaces = nil, nil, nil
		run(prSide, world(pr), grid)
	}

	out := map[string]any{
		"data": data,
		"blink_rules": map[string]float64{
			"skin": float64(rs.skin), "min_distance": float64(rs.minDistance), "travel_min": float64(rs.travelMin),
			"incomplete": float64(rs.incomplete), "side": float64(rs.side), "ground_divisor": float64(rs.groundDivisor),
			"nav_reach": float64(rs.navReach), "nav_diagonal": float64(rs.navDiagonal), "nav_sample": float64(rs.navSample),
			"attempts": float64(rs.attempts), "step_rate": float64(rs.stepRate), "nav_walks": float64(rs.navWalks),
			"voxel_xz": float64(nav.VoxelXZ), "voxel_y": float64(nav.VoxelY), "slope_cos32": float64(ms.New([3]float64{}, 0, nil, data, 0).slopeCos32),
			"in_air": float64(ms.rules.inAir), "shots": collision.Shots,
		},
		"scenarios": scenarios,
	}
	blob, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mover_blink_golden.json"), blob, 0o644); err != nil {
		t.Fatal(err)
	}
}
