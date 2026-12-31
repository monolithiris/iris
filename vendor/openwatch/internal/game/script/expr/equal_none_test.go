// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
)

// TestEqualNoneOneSided follows EQ: the array side is swapped to the left first; none on the left equals
// any false right side; none on the right equals only a false int or float (or an array of one whose element does).
func TestEqualNoneOneSided(t *testing.T) {
	cases := []struct {
		a, b Value
		want bool
	}{
		{nil, nil, true},
		{nil, Asset{}, true}, {Asset{}, nil, false},
		{nil, Entity{}, true}, {Entity{}, nil, false},
		{nil, Handle{}, true}, {Handle{}, nil, false},
		{nil, Vec3{}, true}, {Vec3{}, nil, false},
		{nil, 0, true}, {0, nil, true}, {0.0, nil, true}, {nil, 0.0, true},
		{nil, false, true}, {false, nil, true},
		{nil, Array{}, false}, {Array{}, nil, false}, // swapped: empty array against none
		{nil, Array{0}, true}, {Array{Asset{}}, nil, false},
		{nil, Asset{GUID: guidname.HeroSoldier76}, false}, {1, nil, false}, {nil, 1, false}, {true, nil, false},
	}
	for _, c := range cases {
		if got := Equal(c.a, c.b); got != c.want {
			t.Errorf("Equal(%#v, %#v) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// TestEqualNumbersFollowEQ: int==int exact; int against float |float(i)-f| <= eps; float against float b-eps <= a <= b+eps.
func TestEqualNumbersFollowEQ(t *testing.T) {
	nan := F32(math.NaN())
	cases := []struct {
		a, b Value
		want bool
	}{
		{16777217, 16777216, false}, {1, 1.000005, true}, {1.000005, 1, true}, {1.0, 1.000005, true},
		{1.0, 1.0001, false}, {nan, nan, false}, {0, nan, true}, {Vec3{X: nan}, Vec3{}, true}, {Vec3{X: 1}, Vec3{}, false},
		{Asset{GUID: 5}, 5, false}, {5, Asset{GUID: 5}, false}, {Entity{ID: 5}, 5, false},
	}
	for _, c := range cases {
		if got := Equal(c.a, c.b); got != c.want {
			t.Errorf("Equal(%#v, %#v) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
