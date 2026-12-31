// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
)

// Wrecking Ball's claw (graph 0x14E4): n1 is the grapple state STUStatescriptStateExtender (the class of Widowmaker's hook, nodes/grapple.go) that
// throws the claw along the view at 200 m/s over the length of the variable 6737 (22.2 m here) with the rope's sweep off (m_instantSolve). It
// catches what the main ray meets when the surface's normal does not point up more than m_extraCastMaxYNormal = 0.766 (a slope of up to 40
// degrees from the horizontal is no hold) and the hit passes the attach filter m_hitEntityAcceptFilter (the kill volumes'
// tag refused; the map's own geometry attaches). The end writes the caught flag (435, m_out_IsAccepted) and, caught, the hit's point and
// normal (431, 434); n3 reads 435 and, true, n111 compares the normal (2822) with the same 0.766 again before n23 and n24 set the
// run's flag (instance variable 59) and the rope n2 begins: a ChaseVar of the variable 432, the claw's end, toward the bone 0x13DB of
// the body at 120 m/s (m_rate). Caught nothing, n3 goes to n96, which also begins the rope (through n113, n29, n30, n86 and n90): the
// claw comes back to the hand either way.
//
// SV2's run (gap-sv2) found only misses: "four walls round the body" on a flat floor. What a hit needs is a surface in the 22.2 m of the
// throw whose normal does not point up (a wall, not the floor: the aim was level) in the hull's category: here a vertical wall 9.85 m
// ahead. The test builds it (solidLibrary) and runs the claw to its end.

// wallPlane is a quad across the world through the point, tilted by the angle from vertical (0: a wall), both windings of its two
// triangles so that it is met from either side whatever the mesh culls.
func wallPlane(at [3]float64, degrees float64) []collision.Triangle9 {
	a := degrees * math.Pi / 180
	u := [3]float64{0, math.Cos(a), math.Sin(a)} // up the plane, away from the thrower
	corner := func(s, t float64) [3]float64 { return [3]float64{at[0] + s, at[1] + t*u[1], at[2] + t*u[2]} }
	p, q, r, w := corner(-60, -20), corner(60, -20), corner(60, 20), corner(-60, 20)
	tri := func(a, b, c [3]float64) collision.Triangle9 {
		return collision.Triangle9{a[0], a[1], a[2], b[0], b[1], b[2], c[0], c[1], c[2]}
	}
	return []collision.Triangle9{tri(p, q, r), tri(p, r, w), tri(p, r, q), tri(p, w, r)}
}

type clawRun struct {
	caught     bool // the run's flag (instance variable 59) was set: n111 and n24 passed
	chased     int  // frames the rope n2 was on
	left       []string
	disagrees  []string
	chaseStart int
	stacked    int // frames 0x14E4 n68 (the Stack of #15250, begun by n66's true plug) was on
}

func clawScene(t *testing.T, walls []collision.Triangle9) clawRun { return clawSceneHeld(t, walls, 1) }

// clawSceneHeld throws the claw with its button held for the first held command frames (the pull lets go with the button:
// n47's onBegin begins the LogicalButton n107, whose release plug runs n34 -> n96 -> n90 -> n41).
func clawSceneHeld(t *testing.T, walls []collision.Triangle9, held int) clawRun {
	t.Helper()
	deps := testDeps(t)
	var guid uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Wrecking Ball" {
			guid = h.GUID
		}
	}
	game := practice([2]int{1, 0})
	library := solidLibrary(t, game, walls)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	view := viewOf(t, s.a, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(6, nil) // the ability's start cooldown (about 4 s) is over: a press inside it lapses
	base := activeStates(p)
	clientBase := map[string]bool{}
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			if st.Networked() && st.Active != view.State(p.body, inst.Graph.Index, st.Index) {
				clientBase[fmt.Sprintf("g%X:n%d", inst.Graph.Index, st.Node.Pos)] = true
			}
		}
	}
	var run clawRun
	run.chaseStart = -1
	for i := 0; i < 187; i++ {
		in := input{}
		if i < held {
			in.buttons = 0x02
			if held > 1 {
				in.forward = 1 // rolling on: the ball's speed tiers of 0x1203 (n23, n26, n54) need it
			} // logical button 29, the claw
		}
		drive(0.016, &in)
		for _, inst := range p.bodyScript.Comp.Instances() {
			if inst.Graph.Index != 0x14E4 {
				continue
			}
			for _, st := range inst.States() {
				if st.Active && st.Node.Pos == 68 {
					run.stacked++
				}
			}
			for _, st := range inst.States() {
				if st.Active && st.Node.Pos == 2 && st.Node.Class == "STUStatescriptStateChaseVar" {
					run.chased++
					if run.chaseStart < 0 {
						run.chaseStart = i
					}
				}
			}
			if v := inst.FindVar(1, 59, false); v != nil && fmt.Sprint(v.Value()) == "1" {
				run.caught = true
			}
		}
	}
	for k := range activeStates(p) {
		if !base[k] && !valueWriter(k) && strings.HasPrefix(k, "g14E4:") {
			run.left = append(run.left, k)
		}
	}
	sort.Strings(run.left)
	for _, inst := range p.bodyScript.Comp.Instances() {
		for _, st := range inst.States() {
			key := fmt.Sprintf("g%X:n%d", inst.Graph.Index, st.Node.Pos)
			if !st.Networked() || clientBase[key] {
				continue
			}
			if _, ok := inst.Graph.OwnerSlot(st.Index); ok && st.Active != view.State(p.body, inst.Graph.Index, st.Index) {
				run.disagrees = append(run.disagrees, key)
			}
		}
	}
	return run
}

// Catches: a claw that never ends once it holds (the rope's chase toward the bone standing at its start, gap-sv1), a hold that the
// hit rules refuse for a surface they should take, and the reverse. Over a wall 9.85 m ahead (the aim level): the claw catches, the rope
// n2 runs from the claw's end to the hand at 120 m/s (9.85 m in 5 or 6 command frames) and is over, leaving no state of the graph on
// that was not on before and none that the owner's client holds differently; the same throw at a slope whose normal points up more
// than 0.766 (30 degrees from horizontal, normal Y 0.866) catches nothing (the run's flag stays 0) and the claw comes back the same,
// and with nothing in reach it comes back from the head the miss writes, the getter's at the end (the client's unguarded read
// of a binding with flag A: the throw's start plus the run, past the 22.2 m of the throw), in 12 frames (the rope n2 is
// also the miss's return: n96 begins n113, whose false plug goes to n29, n30, n86 and n90, which begins n2). wb10's row
// (20261031-141609-claw_nobot, #431 6.2 m out) was taken while the server sent the bindings with flag A clear (before c70f6eefb).
func TestTheClawCatchesAWallAndItsRopeEnds(t *testing.T) {
	t.Parallel()
	const spawn = 42.1474609375 // the practice room's spawn z, facing +z
	ahead := [3]float64{54.5654296875, 2.83, spawn + 9.85}
	// wallPlane's angle is the plane's tilt from the vertical: its normal's Y is sin(angle)
	cases := []struct {
		name  string
		walls []collision.Triangle9
		hold  bool
		// frames is the rope's run: the claw's flight end back to the hand at 120 m/s, 1.92 m a command frame: the wall's 9.85 m
		// (a slope of 30 degrees ends the flight at the same place and is no hold), the head a miss writes when nothing is met
		frames [2]int
	}{
		{"a wall", wallPlane(ahead, 0), true, [2]int{4, 8}},
		{"a slope of 60 degrees (normal Y 0.5)", wallPlane(ahead, 30), true, [2]int{4, 8}},
		{"a slope of 30 degrees (normal Y 0.866)", wallPlane(ahead, 60), false, [2]int{4, 8}},
		{"nothing in reach", nil, false, [2]int{11, 13}},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := clawScene(t, c.walls)
			if r.caught != c.hold {
				t.Fatalf("caught %v, want %v", r.caught, c.hold)
			}
			if r.chased < c.frames[0] || r.chased > c.frames[1] {
				t.Errorf("the rope ran %d frames, want %d to %d", r.chased, c.frames[0], c.frames[1])
			}
			if len(r.left) > 0 {
				t.Errorf("3 s after the claw these states are still on: %v", r.left)
			}
			if len(r.disagrees) > 0 {
				t.Errorf("the owner's client holds other states than the server: %v", r.disagrees)
			}
		})
	}
}

// A catch pushes #15250 while the claw is held: the claw's end writes #435 true, n3's true branch (n111 -> n23 -> n24 -> n40)
// begins the pull n47 and leaves #435 on, so n66 (BooleanSwitch on #435, begun by the Entry n67) begins the Stack n68 (#15250,
// the gate n72 of the ball graph 0x1203's top speed tier, whose #15252 == 3 is what begins its TrackTargets n58, list #375). A
// miss writes #435 false and pushes nothing. A claw let go at once ends the pull at its begin (n47's LogicalButton n107 release
// -> n34 -> n96 -> n90 -> n41), which is why a one-frame press never showed #15250 (ds11). Bench gap: the bench ball does not
// reach 15 m/s (#12538), so n58 itself is not driven here.
func TestTheClawsCatchPushesItsStack(t *testing.T) {
	t.Parallel()
	const spawn = 42.1474609375
	ahead := [3]float64{54.5654296875, 2.83, spawn + 9.85}
	for _, c := range []struct {
		name  string
		walls []collision.Triangle9
		push  bool
	}{{"a wall", wallPlane(ahead, 0), true}, {"nothing in reach", nil, false}} {
		c := c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := clawSceneHeld(t, c.walls, 60)
			if (r.stacked > 0) != c.push {
				t.Errorf("n68 (#15250) on %d frames, want it on %v", r.stacked, c.push)
			}
		})
	}
}
