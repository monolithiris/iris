// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// The guide's way from one marker to the next (0B56's first, 0x1BF to 0x20D): its blink (0x992) to the marker beyond the blink's
// 7.5 m is a run toward the marker (the forward key held, its record's throttles and velocity show it), then the blink the rest of the way;
// then, waiting there, it turns to face the player (0x956's STUStatescriptStateAutoFacing on 0x57F), which its records show as its yaw.
func TestTheTutorialsGuideRunsThenBlinksAndFacesThePlayerWhileItWaits(t *testing.T) {
	t.Parallel()
	g := newGuideBench(t)
	g.until(240, "the look step ends: step 2", func() bool { return g.phase() == 2 })
	for _, v := range movedVars {
		g.player.bodyScript.Comp.Set(v, true)
	}
	start := lookSpots[2]
	ran, held := 0.0, false
	for g.now < 1400 && !g.guideAt(followWays[0]) {
		g.play(g.player, 0, 0.016)
		e := g.guide()
		if forward, _ := heldOf(g.m, e); forward > 0 {
			held = true
			ran = math.Hypot(e.Position.X-start[0], e.Position.Z-start[2])
			goal := followWays[0]
			if want := math.Atan2(goal[0]-e.Position.X, goal[2]-e.Position.Z); math.Abs(math.Remainder(e.Yaw-want, 2*math.Pi)) > 0.01 {
				t.Fatalf("it runs facing %.1f degrees, want its blink's marker's way, %.1f", e.Yaw*180/math.Pi, want*180/math.Pi)
			}
			if rec := g.m.madeMovement(e); rec.Throttles != [2]int{0, 127} || rec.InputFrame != nil || rec.Velocity == [3]float64{} {
				t.Fatalf("its record while it runs: throttles %v, input frame %v, velocity %v", rec.Throttles, rec.InputFrame, rec.Velocity)
			}
		}
	}
	if !held || ran < 2 || !g.guideAt(followWays[0]) {
		t.Fatalf("held keys %v, ran %.1f m from 0x1BF, at 0x20D %v: want a run of a few metres, then the blink", held, ran, g.guideAt(followWays[0]))
	}
	if forward, _ := heldOf(g.m, g.guide()); forward != 0 {
		t.Fatal("it still holds its keys after its blink")
	}
	g.play(g.player, 0, 2)
	e, p := g.guide(), g.player.mover.Position
	want := math.Atan2(p[0]-e.Position.X, p[2]-e.Position.Z)
	if d := math.Abs(math.Remainder(e.Yaw-want, 2*math.Pi)); d > 0.03 {
		t.Fatalf("waiting at 0x20D it faces %.1f degrees, want the player's way, %.1f", e.Yaw*180/math.Pi, want*180/math.Pi)
	}
	if got := g.m.madeMovement(e).Yaw; got != int(math.RoundToEven(e.Yaw*65536/(2*math.Pi))) {
		t.Fatalf("its record's yaw %d is not its own", got)
	}
}

// With the game installed (the tutorial's own collision): the guide runs every leg between its markers, from its spawn through
// the look step's three and the movement step's three (up the stairs to the ledge 0x20F), on the walkable way: every frame its
// feet are on the floor, nothing of the map is in its body or over its head, it never rises or falls more than a step in a
// frame of its run, it never stands still on the way, and it ends each leg on its marker. Its blinks take it on along the way
// (no frame's move is longer than a blink's 7.5 m). Each leg is logged: where it ends, how long it takes, its blinks and how
// near a wall it came. Skipped where the game is not.
func TestOnTheTutorialsCollisionTheGuideRunsTheWalkableWayOfEveryLeg(t *testing.T) {
	t.Parallel()
	lib, err := installedLibrary(t)
	if err != nil {
		t.Fatal(err)
	}
	mode := uint64(guidname.ModeTutorial)
	if lib.WorldFor(guidname.MapTutorial, "Tutorial", true, &mode) == nil {
		t.Skip("the game's files cannot be read here")
	}
	// the map's navigation loads in the background (collision.Library.Navigation); a way planned before it is in finds none, and
	// the guide stands, then dashes the whole leg: the legs came 50 ms after it loaded on 65d76a569 and before it with faster ticks
	lib.Navigation(guidname.MapTutorial)
	lib.Wait()
	g := newGuideBenchWith(t, func(d *Deps) { d.Collision = lib })
	type frame struct {
		at        [3]float64
		now       float64
		runs      bool
		throttles [2]int     // its movement record's
		velocity  [3]float64 // its movement record's
		input     *int       // its movement record's last frame with keys (nil: this one)
	}
	var frames []frame
	g.onTick = func() {
		if e := g.guide(); e != nil {
			forward, _ := heldOf(g.m, e)
			rec := g.m.madeMovement(e)
			frames = append(frames, frame{at: [3]float64{e.Position.X, e.Position.Y, e.Position.Z}, now: g.now, runs: forward > 0,
				throttles: rec.Throttles, velocity: rec.Velocity, input: rec.InputFrame})
		}
	}
	g.until(240, "the look step ends: step 2", func() bool { return g.phase() == 2 })
	for _, v := range movedVars {
		g.player.bodyScript.Comp.Set(v, true)
	}
	for _, spot := range followWays {
		g.until(60, "the guide reaches its follow marker", func() bool { return g.guideAt(spot) })
		g.play(g.player, 0, 1)
		g.standBeside(spot)
	}
	// every frame it stands, its record holds no key and no speed, and once it has run, names the last frame it held its keys
	// in (as a training bot's), not "never", so that its client does not run it in place
	inPlace := func(what string, from int) {
		ran := false
		for i := from + 1; i < len(frames); i++ {
			f := frames[i]
			ran = ran || f.runs
			if f.at != frames[i-1].at {
				continue
			}
			if f.throttles != [2]int{} || f.velocity != [3]float64{} {
				t.Errorf("%s: at %.1f s it stands at %v, its record throttles %v velocity %v", what, f.now, f.at, f.throttles, f.velocity)
			}
			if ran && (f.input == nil || *f.input == world.NoInput) {
				t.Errorf("%s: at %.1f s it stands after a run, its record's last frame with keys is its own or never", what, f.now)
			}
		}
	}
	inPlace("the legs", 0)
	world := g.m.collisionWorld()
	markers := append(append([][3]float64{guideSpawn}, lookSpots...), followWays...)
	names := []string{"16D", "1A9", "1E5", "1BF", "20D", "20E", "20F"}
	k := 0 // the frame it stood on the leg's first marker last
	for leg := 1; leg < len(markers); leg++ {
		from, to := markers[leg-1], markers[leg]
		on := func(f frame, m [3]float64) bool {
			return math.Hypot(math.Hypot(f.at[0]-m[0], f.at[1]-m[1]), f.at[2]-m[2]) < 0.01
		}
		for k < len(frames) && !on(frames[k], from) {
			k++
		}
		for k+1 < len(frames) && on(frames[k+1], from) {
			k++
		}
		end := k + 1
		for end < len(frames) && !on(frames[end], to) {
			end++
		}
		if end >= len(frames) {
			t.Fatalf("leg %s to %s: it never stood on %s", names[leg-1], names[leg], names[leg])
		}
		var blinks []string
		still, nearest, highest := 0.0, math.Inf(1), 0.0
		for i := k + 1; i <= end; i++ {
			f, before := frames[i], frames[i-1]
			moved := math.Hypot(f.at[0]-before.at[0], f.at[2]-before.at[2])
			switch {
			case moved > 7.5+0.01:
				t.Errorf("leg %s to %s: it went %.1f m in a frame at %.1f s, more than a blink", names[leg-1], names[leg], moved, f.now)
			case moved > 0.5:
				blinks = append(blinks, fmt.Sprintf("%.1f m at %.2f s", moved, f.now-frames[k].now))
			case moved < 1e-6:
				still += f.now - before.now
			default:
				if rise := math.Abs(f.at[1] - before.at[1]); rise > highest {
					highest = rise
				}
			}
			ground, ok := world.Ground(f.at[0], f.at[2], f.at[1]+0.6, f.at[1]-4, collision.Mover)
			if !ok || math.Abs(ground.Y-f.at[1]) > 0.05 {
				t.Errorf("leg %s to %s: at %.2f %.2f %.2f its feet are not on the floor (%.2f, %v)", names[leg-1], names[leg], f.at[0], f.at[1], f.at[2], ground.Y, ok)
			}
			if over, ok := world.Ground(f.at[0], f.at[2], f.at[1]+1.8, f.at[1]+0.1, collision.Mover); ok {
				t.Errorf("leg %s to %s: at %.2f %.2f %.2f the map is in its body, %.2f m over its feet", names[leg-1], names[leg], f.at[0], f.at[1], f.at[2], over.Y-f.at[1])
			}
			for a := 0; a < 16; a++ {
				dx, dz := math.Sin(float64(a)*math.Pi/8), math.Cos(float64(a)*math.Pi/8)
				for _, h := range []float64{0.7, 1.4} {
					if d, _, hit := world.RayHit([3]float64{f.at[0], f.at[1] + h, f.at[2]}, [3]float64{dx, 0, dz}, 2, collision.Mover, nil); hit && d < nearest {
						nearest = d
					}
				}
			}
		}
		if highest > 0.6 {
			t.Errorf("leg %s to %s: it rose or fell %.2f m in a frame of its run, more than a step", names[leg-1], names[leg], highest)
		}
		if still > 0.05 {
			t.Errorf("leg %s to %s: it stood still %.2f s on its way", names[leg-1], names[leg], still)
		}
		if nearest < 0.3 {
			t.Errorf("leg %s to %s: it came %.2f m from a wall", names[leg-1], names[leg], nearest)
		}
		last := frames[end].at
		t.Logf("leg %s to %s: %.1f m straight, took %.2f s, blinks %v, ended at %.2f %.2f %.2f; nearest wall %.2f m, highest rise in a frame %.3f m, still %.2f s",
			names[leg-1], names[leg], math.Hypot(to[0]-from[0], to[2]-from[2]), frames[end].now-frames[k].now, blinks, last[0], last[1], last[2], nearest, highest, still)
		k = end
	}

	// a way it has none of: from the ledge 0x20F to the jump's area above it (no walk up there, and the straight way meets the
	// ledge's face): it stands with no key held
	e, before := g.guide(), len(frames)
	driver := e.Component().World.(nodes.BodyDriver)
	driver.RunToward(expr.Vec3{X: jumpArea[0], Y: jumpArea[1], Z: jumpArea[2]}, 7.5)
	if !driver.HoldInput(1, 0) {
		t.Fatal("the guide took no keys")
	}
	at := e.Position
	g.play(g.player, 0, 1)
	if e.Position != at {
		t.Errorf("with no way it moved from %+v to %+v", at, e.Position)
	}
	inPlace("no way", before-1)
}
