// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import "testing"

// segmentCaster blocks every cast that crosses the plane x = wall.
type segmentCaster struct{ wall float32 }

func (c segmentCaster) Cast(from, to [3]float32) (hit, normal [3]float32, blocked bool) {
	if (from[0]-c.wall)*(to[0]-c.wall) < 0 {
		return [3]float32{c.wall, from[1], from[2]}, [3]float32{-1, 0, 0}, true
	}
	return [3]float32{}, [3]float32{}, false
}

// The finder's constraints as the 's tests a candidate's point (cases derived by hand from its listing):
// a sphere of rule 0 drops a point inside it, of rule 1 one outside it; markup spheres (rule 2) need one that holds the point,
// in any order; a sight drops the point when its line from the point moved by From to To is blocked.
func TestTheFinderConstraintsAreTheClients(t *testing.T) {
	at := v3{10, 0, 0}
	cases := []struct {
		name string
		p    Params
		want bool
	}{
		{"no constraint", Params{}, true},
		{"outside a rule-0 sphere", Params{Spheres: []Sphere{{Center: v3{0, 0, 0}, Radius: 5, Rule: SphereOutside}}}, true},
		{"inside a rule-0 sphere", Params{Spheres: []Sphere{{Center: v3{9, 0, 0}, Radius: 5, Rule: SphereOutside}}}, false},
		{"inside a rule-1 sphere", Params{Spheres: []Sphere{{Center: v3{0, 10, 0}, Radius: 40, Rule: SphereInside}}}, true},
		{"outside a rule-1 sphere", Params{Spheres: []Sphere{{Center: v3{50, 0, 0}, Radius: 40, Rule: SphereInside}}}, false},
		{"in the second markup sphere", Params{Spheres: []Sphere{{Center: v3{30, 0, 0}, Radius: 3, Rule: SphereAny}, {Center: v3{11, 0, 0}, Radius: 3, Rule: SphereAny}}}, true},
		{"in no markup sphere", Params{Spheres: []Sphere{{Center: v3{30, 0, 0}, Radius: 3, Rule: SphereAny}}}, false},
		{"a clear sight", Params{Sights: []Sight{{From: v3{0, 1, 0}, To: v3{20, 1, 0}}}}, true},
		{"a blocked sight", Params{Sights: []Sight{{From: v3{0, 1, 0}, To: v3{0, 1, 0}}}}, false},
	}
	for _, c := range cases {
		if got := c.p.admits(segmentCaster{wall: 5}, at); got != c.want {
			t.Errorf("%s: admitted %v, want %v", c.name, got, c.want)
		}
	}
}
