// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: a search's cone tested otherwise than the client's "Sphere Dir": a cube of half-size radius round the centre,
// then the cosine between the direction and the way from the centre in three dimensions, no cone at a cosine of -1 (360 degrees).
func TestTheSearchsConeIsTheClientsSphereDir(t *testing.T) {
	centre := expr.Vec3{X: 1, Y: 0, Z: 1}
	forward := newSphereDir(centre, 10, expr.Vec3{Z: 2}, 45*math.Pi/180)
	for _, c := range []struct {
		name string
		at   expr.Vec3
		want bool
	}{
		{"ahead", expr.Vec3{X: 1, Z: 6}, true},
		{"30 degrees off", expr.Vec3{X: 1 + 5*math.Sin(math.Pi/6), Z: 1 + 5*math.Cos(math.Pi/6)}, true},
		{"60 degrees off", expr.Vec3{X: 1 + 5*math.Sin(math.Pi/3), Z: 1 + 5*math.Cos(math.Pi/3)}, false},
		{"behind", expr.Vec3{X: 1, Z: -4}, true}, // on the axis's line: the client passes it
		{"behind and aside", expr.Vec3{X: 2, Z: -4}, false},
		{"ahead and high", expr.Vec3{X: 1, Y: 6, Z: 4}, false}, // 63 degrees up: the cone is three dimensional
		{"outside the cube", expr.Vec3{X: 1, Z: 12}, false},
	} {
		if got := forward.passes(c.at); got != c.want {
			t.Errorf("%s: passes %v, want %v", c.name, got, c.want)
		}
	}
	round := newSphereDir(centre, 10, expr.Vec3{Z: 1}, math.Pi)
	if !round.passes(expr.Vec3{X: 2, Z: -4}) {
		t.Error("a 360 degree cone refused a point behind and aside")
	}
}
