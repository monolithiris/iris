// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav_test

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
)

// nothingStops is a Bridge of a map with no collision: every gap's landing and every ledge is taken, so that only the walkable set and the
// walker's rules decide.
func nothingStops(a, b [3]float32) bool { return true }

// reaches reports whether a way under the rules ends at the goal's voxel (TowardRuled ends a way that falls short at the voxel nearest it).
func reaches(g *nav.Grid, from, to [3]float32, rules nav.Rules) bool {
	way, ok := g.TowardRuled(from, to, 0.5, nothingStops, nothingStops, nil, nil, rules)
	return ok && way[len(way)-1] == to
}

// Catches: a walker's drop and jump limits from its data (STUStatescriptStateMovementAspect_JumpDown and _JumpUp m_maxJumpHeight: the
// Trooper's 10, the Null Sector bodies' 3, the Assassin's 5 up) not bounding its way. On Retribution's map (0x079F) a ledge of 95 nodes
// stands 5.6 m over the main floor beside it, joined to it by no step: from the ledge the way down is refused at a drop of 3 m and taken
// at 10 m; from the floor the way up is refused at a jump of 1.4 m (the stand-in's) and taken at 5 m.
func TestAWayDropsAndJumpsAsFarAsTheWalkersDataAllows(t *testing.T) {
	g := searchLibrary(t).NavigationNow(guidname.MapRialtoArchives)
	if g == nil {
		t.Fatal("Retribution's map: no navigation")
	}
	ledge, floor := [3]float32{-94.875, 11.549166, -140.375}, [3]float32{-93.875, 5.95151, -138.875}
	if island, ok := g.IslandOf(ledge); !ok || island.Main || island.Nodes != 95 {
		t.Fatalf("the ledge %v is on %+v (%v), want an island of 95 nodes", ledge, island, ok)
	}
	if island, ok := g.IslandOf(floor); !ok || !island.Main {
		t.Fatalf("the floor %v is on %+v (%v), want the main island", floor, island, ok)
	}
	for _, c := range []struct {
		name     string
		from, to [3]float32
		leaps    nav.Leaps
		want     bool
	}{
		{"down at 3 m", ledge, floor, nav.Leaps{Down: 3}, false},
		{"down at 10 m", ledge, floor, nav.Leaps{Down: 10}, true},
		{"up at 1.4 m", floor, ledge, nav.Leaps{Up: 1.4}, false},
		{"up at 5 m", floor, ledge, nav.Leaps{Up: 5}, true},
	} {
		if got := reaches(g, c.from, c.to, nav.Rules{Leaps: c.leaps}); got != c.want {
			t.Errorf("%s: the way reaches its goal %v, want %v", c.name, got, c.want)
		}
	}
}

// nearestTo is how near a way from a start comes to a point, along the floor.
func nearestTo(start [3]float32, way [][3]float32, p [3]float32) float64 {
	nearest := math.Inf(1)
	prev := start
	for _, at := range way {
		for k := 0; k <= 32; k++ {
			f := float32(k) / 32
			x, z := prev[0]+(at[0]-prev[0])*f, prev[2]+(at[2]-prev[2])*f
			nearest = min(nearest, math.Hypot(float64(x-p[0]), float64(z-p[2])))
		}
		prev = at
	}
	return nearest
}

// Catches: a path constraint not taken by the way (STUStatescriptStatePathConstraint_DistanceFromTarget with m_usage PATHFIND: the
// common one of the data is a radius round the AI's target, m_height 2, m_maxExtraCost 30). On Retribution's main floor a way between two
// places 22 m apart passes 3.5 m from their middle (by the client's step costs it goes round by a landing 1 voxel up); with a constraint of
// radius 10 and extra cost 30 there it keeps 3 m farther off it; with one that rejects what is inside 6 m it never comes within 6 m; and a
// walker standing inside a rejecting constraint has no way.
func TestAWayKeepsOffWhatItsConstraintsName(t *testing.T) {
	g := searchLibrary(t).NavigationNow(guidname.MapRialtoArchives)
	if g == nil {
		t.Fatal("Retribution's map: no navigation")
	}
	middle := [3]float32{-39.875, -0.3458535, -85.375}
	a, okA := g.Nearest([3]float32{middle[0] - 8, middle[1], middle[2] - 8})
	b, okB := g.Nearest([3]float32{middle[0] + 8, middle[1], middle[2] + 8})
	if !okA || !okB {
		t.Fatal("no walkable voxel at the ends")
	}
	from, to := a.Point(), b.Point()
	near := func(constraints ...nav.Constraint) (float64, bool) {
		way, ok := g.TowardRuled(from, to, 0.5, nothingStops, nothingStops, nil, nil, nav.Rules{Leaps: nav.StandInLeaps, Constraints: constraints})
		if !ok || way[len(way)-1] != to {
			return 0, false
		}
		return nearestTo(from, way, middle), true
	}
	free, ok := near()
	if !ok || free > 4 {
		t.Fatalf("with no constraint the way comes %.2f m from the middle (reached %v), want within 4 m", free, ok)
	}
	if d, ok := near(nav.Constraint{Center: middle, Radius: 10, Height: 2, MaxExtra: 30}); !ok || d < free+3 {
		t.Errorf("with a constraint of radius 10 and extra cost 30 the way comes %.2f m from the middle (reached %v), want over %.2f m", d, ok, free+3)
	}
	if d, ok := near(nav.Constraint{Center: middle, Radius: 6, Height: 2, RejectInside: true}); !ok || d < 6 {
		t.Errorf("with a constraint rejecting 6 m the way comes %.2f m from the middle (reached %v), want 6 m or more", d, ok)
	}
	inside := nav.Constraint{Center: from, Radius: 2, Height: 2, RejectInside: true}
	if way, ok := g.TowardRuled(from, to, 0.5, nothingStops, nothingStops, nil, nil, nav.Rules{Leaps: nav.StandInLeaps, Constraints: []nav.Constraint{inside}}); ok {
		t.Errorf("a walker inside a rejecting constraint has a way of %d points", len(way))
	}
}

// Catches: a walker standing deep inside a box (a shut door's, a cut's) kept in it. The client's search lets a node inside a volume step
// anywhere, paying d + 16 a step, and never lets a node outside enter one; the server's earlier rule freed only 1 m
// round the start. On Retribution's main floor a box 3 m round the walker leaves it 3 m from every side, and the way reaches a goal 8 m
// off; a way from outside the box to a goal inside it does not.
func TestAWalkerInsideABoxWalksOutOfItAndNoWayEntersOne(t *testing.T) {
	g := searchLibrary(t).NavigationNow(guidname.MapRialtoArchives)
	if g == nil {
		t.Fatal("Retribution's map: no navigation")
	}
	floor := [3]float32{-93.875, 5.95151, -138.875}
	box := []nav.Box{{Low: [3]float32{floor[0] - 3, floor[1] - 2, floor[2] - 3}, High: [3]float32{floor[0] + 3, floor[1] + 2, floor[2] + 3}}}
	var goal [3]float32
	found := false
	for _, d := range [][2]float32{{8, 0}, {-8, 0}, {0, 8}, {0, -8}, {6, 6}, {-6, -6}, {6, -6}, {-6, 6}} {
		p := [3]float32{floor[0] + d[0], floor[1], floor[2] + d[1]}
		if v, ok := g.Locate(p); ok && reaches(g, floor, v.Point(), nav.Rules{Leaps: nav.StandInLeaps}) {
			goal, found = v.Point(), true
			break
		}
	}
	if !found {
		t.Fatal("no goal 8 m off the floor's point that a way reaches with no box")
	}
	way, ok := g.TowardRuled(floor, goal, 0.5, nothingStops, nothingStops, box, nil, nav.Rules{Leaps: nav.StandInLeaps})
	if !ok || way[len(way)-1] != goal {
		t.Fatalf("from inside the box: way %v (%v), want one that ends at %v", way, ok, goal)
	}
	way, ok = g.TowardRuled(goal, floor, 0.5, nothingStops, nothingStops, box, nil, nav.Rules{Leaps: nav.StandInLeaps})
	if ok && way[len(way)-1] == floor {
		t.Fatalf("into the box: way %v ends at its goal inside it", way)
	}
}
