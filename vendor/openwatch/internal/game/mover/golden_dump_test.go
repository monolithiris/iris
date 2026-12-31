// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/roles"
	"openwatch/internal/game/world"
)

// The client's mover port (OpenWatchClient crates/ow-world/src/mover.rs) replays these ticks: the same triangles, the same
// rules and body data as read here, the same commands. OW_MOVER_GOLDEN=<dir> writes testdata/mover_walk_golden.json there.

type goldenTick struct {
	Frame       int        `json:"frame"`
	Pos         [3]float64 `json:"pos"`
	Vel         [3]float64 `json:"vel"`
	Flags       int        `json:"flags"`
	Spring      float64    `json:"spring"`
	SpringSpeed float64    `json:"spring_speed"`
}

type goldenCommand struct {
	Frame   int `json:"frame"`
	Forward int `json:"forward"`
	Right   int `json:"right"`
	Yaw     int `json:"yaw"`
	Buttons int `json:"buttons"`
}

type goldenScenario struct {
	Name      string                `json:"name"`
	Triangles []collision.Triangle9 `json:"triangles"`
	Start     [3]float64            `json:"start"`
	Yaw       int                   `json:"yaw"`
	Commands  []goldenCommand       `json:"commands"`
	Ticks     []goldenTick          `json:"ticks"`
}

func goldenCommands() []goldenCommand {
	var list []goldenCommand
	for f := 1; f <= 100; f++ {
		c := goldenCommand{Frame: f, Yaw: 16384}
		if f <= 60 {
			c.Forward = 127
		}
		if f >= 40 && f <= 50 {
			c.Right = 127
		}
		if f == 20 || f == 21 || f == 80 {
			c.Buttons = commands.Jump
		}
		list = append(list, c)
	}
	return list
}

// crouchCommands walk under the crouch world's slab crouched (crouch held 5..30), let go under it (the stand does not fit:
// body.Fits) and stand up past its end.
func crouchCommands() []goldenCommand {
	var list []goldenCommand
	for f := 1; f <= 100; f++ {
		c := goldenCommand{Frame: f, Yaw: 16384}
		if f <= 70 {
			c.Forward = 127
		}
		if f >= 5 && f <= 30 {
			c.Buttons = commands.Crouch
		}
		list = append(list, c)
	}
	return list
}

func goldenWorlds() map[string][]collision.Triangle9 {
	const s = 50.0
	floor := func(x0, x1, y float64) []collision.Triangle9 {
		return []collision.Triangle9{{x0, y, -s, x0, y, s, x1, y, s}, {x0, y, -s, x1, y, s, x1, y, -s}}
	}
	step := append(floor(-s, 4, 0), floor(4, s, 0.25)...)
	step = append(step, collision.Triangle9{4, 0, -s, 4, 0.25, s, 4, 0.25, -s}, collision.Triangle9{4, 0, -s, 4, 0, s, 4, 0.25, s})
	h := 6 * math.Tan(15*math.Pi/180)
	ramp := append(floor(-s, 4, 0), floor(10, s, h)...)
	ramp = append(ramp, collision.Triangle9{4, 0, -s, 4, 0, s, 10, h, s}, collision.Triangle9{4, 0, -s, 10, h, s, 10, h, -s})
	// wall: a 3 m wall turned 30 degrees off the walk (x = 1.5 + z tan 30), walked into and slid along; ledge: the floor
	// ends at x = 1 over a floor 1.5 m lower (a vertical face between), walked off.
	k := math.Tan(30 * math.Pi / 180)
	wall := append(floor(-s, s, 0), collision.Triangle9{1.5 - s*k, 0, -s, 1.5 + s*k, 0, s, 1.5 + s*k, 3, s},
		collision.Triangle9{1.5 - s*k, 0, -s, 1.5 + s*k, 3, s, 1.5 - s*k, 3, -s})
	ledge := append(floor(-s, 1, 0), floor(1, s, -1.5)...)
	ledge = append(ledge, collision.Triangle9{1, -1.5, -s, 1, 0, s, 1, 0, -s}, collision.Triangle9{1, -1.5, -s, 1, -1.5, s, 1, 0, s})
	// crouch: a slab 1.4 m over the floor from x = 1.2 to 4.5 (its underside: two triangles).
	crouch := append(floor(-s, s, 0), collision.Triangle9{1.2, 1.4, -s, 4.5, 1.4, s, 1.2, 1.4, s}, collision.Triangle9{1.2, 1.4, -s, 4.5, 1.4, -s, 4.5, 1.4, s})
	return map[string][]collision.Triangle9{"flat": floor(-s, s, 0), "step": step, "ramp": ramp, "wall": wall, "ledge": ledge, "crouch": crouch}
}

func TestDumpMoverWalkGolden(t *testing.T) {
	dir := os.Getenv("OW_MOVER_GOLDEN")
	if dir == "" {
		t.Skip("OW_MOVER_GOLDEN not set")
	}
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	r := ms.rules
	data := DefaultData()
	out := map[string]any{
		"dt": world.TickSeconds,
		"rules": map[string]float64{
			"gravity": r.gravity, "land_limit": r.landLimit, "spring_rest": r.springRest, "probe_factor": r.probeFactor,
			"in_air": float64(r.inAir), "abyss": r.abyss, "slope_limit": float64(r.slopeLimit), "fit_radii": float64(r.fitRadii),
			"shape_small": float64(r.shapeSmall), "segment_part": float64(r.segmentPart), "time_scale": r.timeScale,
			"crouch_again": r.crouchAgain, "view_no_limit": r.viewNoLimit, "wall_normal": r.wallNormal, "rounds": float64(r.rounds),
			"circle_scale": r.circleScale, "disc_radius": float64(r.discRadius), "ray_disc_spread": float64(r.rayDiscSpread),
			"ray_nudge": float64(r.rayNudge), "ray_below": float64(r.rayBelow), "face_reach": float64(r.faceReach),
			"face_slack": float64(r.faceSlack), "plane_steep": float64(r.planeSteep),
		},
		"data": data, "category": collision.Team0,
	}
	var scenarios []goldenScenario
	worlds := goldenWorlds()
	for _, name := range []string{"flat", "step", "ramp", "wall", "ledge", "crouch"} {
		tris := worlds[name]
		w := collision.NewWorld(tris, nil, nil, name, nil)
		m := ms.New([3]float64{}, 16384, w, data, collision.Team0)
		sc := goldenScenario{Name: name, Triangles: tris, Yaw: 16384, Commands: goldenCommands()}
		if name == "crouch" {
			sc.Commands = crouchCommands()
		}
		prev := uint32(0)
		for _, gc := range sc.Commands {
			c := commands.Command{Frame: uint32(gc.Frame), Follows: prev, Forward: gc.Forward, Right: gc.Right, Yaw: gc.Yaw,
				Buttons: gc.Buttons, Subframe: commands.NoSubframe}
			prev = c.Frame
			m.Step(c, world.TickSeconds, gc.Frame)
			sc.Ticks = append(sc.Ticks, goldenTick{Frame: gc.Frame, Pos: m.Position, Vel: m.Velocity, Flags: m.flags,
				Spring: m.spring, SpringSpeed: m.springSpeed})
		}
		scenarios = append(scenarios, sc)
	}
	out["scenarios"] = scenarios
	// The disc ground on its own (probe.go discGround): columns across the ramp's foot and top, the wall and the ledge,
	// feet from 0.3 above to 0.3 below the floor, a short and a long reach.
	var discs []map[string]any
	for _, name := range []string{"ramp", "wall", "ledge", "step"} {
		w := collision.NewWorld(worlds[name], nil, nil, name, nil)
		m := ms.New([3]float64{}, 16384, w, data, collision.Team0)
		radius, _ := m.capsule(false)
		for x := -1.0; x <= 11.0; x += 0.23 {
			for _, z := range []float64{0, 0.7} {
				for _, y := range []float64{-1.6, -0.3, -0.05, 0, 0.1, 0.3, 0.6, 1.2} {
					for _, reach := range []float64{0.1, 0.5} {
						g, ok, under := m.discGround(x, y, z, radius, reach, false)
						discs = append(discs, map[string]any{"world": name, "at": [3]float64{x, y, z}, "radius": radius, "reach": reach,
							"ok": ok, "y": g.Y, "normal": g.Normal, "surface": g.Surface, "under": under})
					}
				}
			}
		}
	}
	out["discs"] = discs
	b, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mover_walk_golden.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}
