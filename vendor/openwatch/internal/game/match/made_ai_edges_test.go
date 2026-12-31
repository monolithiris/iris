// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/driver"
)

// ledgeFloor is a floor that ends at x = edge: a walk stops where its line crosses it, at the floor's height (0), as
// nav.Grid.WalkFloor ends a walk that finds no neighbour (T < 1).
type ledgeFloor struct {
	edge  float32
	walks int
}

func (f *ledgeFloor) WalkFloor(start, end [3]float32) nav.FloorWalk {
	f.walks++
	if end[0] <= f.edge || end[0] == start[0] {
		return nav.FloorWalk{Point: [3]float32{end[0], 0, end[2]}, T: 1}
	}
	t := (f.edge - start[0]) / (end[0] - start[0])
	return nav.FloorWalk{Point: [3]float32{f.edge, 0, start[2] + t*(end[2]-start[2])}, T: t}
}

// brinkFloor stops a walk toward -x at once.
type brinkFloor struct{}

func (brinkFloor) WalkFloor(start, end [3]float32) nav.FloorWalk {
	if end[0] < start[0] {
		return nav.FloorWalk{Point: start}
	}
	return nav.FloorWalk{Point: end, T: 1}
}

// Cases derived by hand from the update, with the data's edge
// mutator (0x0D80 n2: look-ahead 2, width 2, weight 1, update SLOW 0.2 s, moved 1). A unit at the origin walking along +z
// has its side up x way = (1, 0, 0). A floor ending 0.4 m to that side stops the right-hand walk 0.4 m on (from a start lifted
// 0.1: sqrt(0.4^2 + 0.1^2) = 0.41231 from it), the left one goes its whole half width: the push is (1 - 1/0.41231) x 1, against
// the side (the right is the nearer), +1.42536 x (1, 0, 0) as a share. The next frame casts nothing (0.2 s not up, no move) and
// pushes nothing; a floor clear on both sides, or with stops on both within the half width, pushes nothing.
func TestTheEdgeMutatorPushesAsTheClientsUpdate(t *testing.T) {
	e := driver.EdgeAvoidance{On: true, Lookahead: 2, Width: 2, Weight: 1, Period: 0.2, Moved: 1}
	floor := &ledgeFloor{edge: 0.4}
	var w edgeWatch
	got := w.avoid(floor, e, [3]float32{}, [3]float32{0, 0, 10}, [2]float64{0, 1}, 1.0/60)
	want := 1 - 1/math.Sqrt(0.4*0.4+0.1*0.1)
	if math.Abs(got[0]+want) > 1e-5 || got[1] != 0 || floor.walks != 3 {
		t.Fatalf("by a floor's end 0.4 m to the side the push is %v after %d walks, want (%.5f, 0) after 3", got, floor.walks, -want)
	}
	if got := w.avoid(floor, e, [3]float32{0, 0, 0.1}, [3]float32{0, 0, 10}, [2]float64{0, 1}, 1.0/60); got != ([2]float64{}) || floor.walks != 3 {
		t.Fatalf("the frame after, the push is %v after %d walks, want none and no walk", got, floor.walks)
	}
	var clear edgeWatch
	if got := clear.avoid(&ledgeFloor{edge: 10}, e, [3]float32{}, [3]float32{0, 0, 10}, [2]float64{0, 1}, 1.0/60); got != ([2]float64{}) {
		t.Fatalf("on a clear floor the push is %v, want none", got)
	}
	var narrow edgeWatch
	both := &bothSides{}
	if got := narrow.avoid(both, e, [3]float32{}, [3]float32{0, 0, 10}, [2]float64{0, 1}, 1.0/60); got != ([2]float64{}) {
		t.Fatalf("with stops on both sides the push is %v, want none", got)
	}
	// the walk against the side stops where it began: the distance 0 the push divides by
	var brink edgeWatch
	if got := brink.avoid(brinkFloor{}, e, [3]float32{}, [3]float32{0, 0, 10}, [2]float64{0, 1}, 1.0/60); got != ([2]float64{}) {
		t.Fatalf("with an edge at distance 0 the push is %v, want none", got)
	}
}

func TestAvoidEdgesKeepsASupportedRouteThroughMoveMutators(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		route, combined, want [2]float64
		lookahead             float64
	}{
		{"combined heading leaves floor", [2]float64{0, 1}, [2]float64{0.75, 1}, [2]float64{0, 1}, 2},
		{"waypoint limits probe", [2]float64{0, 1}, [2]float64{0.75, 1}, [2]float64{0.75, 1}, 0.5},
		{"route allows an unsupported segment", [2]float64{1, 0}, [2]float64{0.75, 1}, [2]float64{0.75, 1}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			floor := &ledgeFloor{edge: 0.4}
			got := supportedWay(floor, [3]float32{}, tc.route, tc.combined, tc.lookahead)
			if got != tc.want {
				t.Errorf("move combined to %v, want %v", got, tc.want)
			}
		})
	}
}

// bothSides stops every sideways walk 0.3 m on and lets the walk ahead go.
type bothSides struct{}

func (bothSides) WalkFloor(start, end [3]float32) nav.FloorWalk {
	if end[0] == start[0] {
		return nav.FloorWalk{Point: end, T: 1}
	}
	sign := float32(1)
	if end[0] < start[0] {
		sign = -1
	}
	return nav.FloorWalk{Point: [3]float32{start[0] + 0.3*sign, 0, start[2]}, T: 0.3}
}

// Cases derived by hand from the formation update: a follower 2 m behind its leader's
// side whose path ends 1 m short of where the leader's offset puts it is pushed back along the way, a unit (0, -1); the same
// beyond m_ignoreBeyondDistance (0x102F n87: 5) or with the offsets kept is pushed nowhere.
func TestTheFormationMutatorKeepsTheLeadersOffset(t *testing.T) {
	self, selfEnd := [3]float32{0, 0, 0}, [3]float32{0, 0, 9}
	leader, leaderEnd := [3]float32{2, 0, 0}, [3]float32{2, 0, 10}
	if got := formation(self, selfEnd, leader, leaderEnd, 5); math.Abs(got[0]) > 1e-6 || math.Abs(got[1]+1) > 1e-6 {
		t.Fatalf("the push is %v, want (0, -1)", got)
	}
	if got := formation(self, selfEnd, [3]float32{6, 0, 0}, [3]float32{6, 0, 10}, 5); got != ([2]float64{}) {
		t.Fatalf("beyond 5 m the push is %v, want none", got)
	}
	if got := formation(self, [3]float32{0, 0, 10}, leader, leaderEnd, 5); got != ([2]float64{}) {
		t.Fatalf("with the offsets kept the push is %v, want none", got)
	}
}
