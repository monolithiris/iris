// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
)

// unpack is the client's 0xDB1360: a payload direction back to a vector.
func unpack(yaw, pitch any) expr.Vec3 {
	y := float64(yaw.(int)-0x8000) * math.Pi / 32768
	p := float64(pitch.(int)-0x8000) * math.Pi / 65536
	return expr.Vec3{X: math.Sin(y) * math.Cos(p), Y: math.Sin(p), Z: math.Cos(y) * math.Cos(p)}
}

func cross(a, b expr.Vec3) expr.Vec3 {
	return expr.Vec3{X: a.Y*b.Z - a.Z*b.Y, Y: a.Z*b.X - a.X*b.Z, Z: a.X*b.Y - a.Y*b.X}
}

func near(a, b expr.Vec3) bool {
	return math.Abs(a.X-b.X) < 1e-3 && math.Abs(a.Y-b.Y) < 1e-3 && math.Abs(a.Z-b.Z) < 1e-3
}

// Catches: a spray whose decal is not where the client draws it.
// Oracle: the client's Aim_WordsToVector 0xdb1360, "found", and 0x98ac85 in 0x98a070.
func TestSprayPayloadPlacesTheDecalAsTheClientBuildsIt(t *testing.T) {
	for _, c := range []struct {
		name            string
		dir, normal, up expr.Vec3
	}{
		{"wall ahead", expr.Vec3{Z: 1}, expr.Vec3{Z: -1}, expr.Vec3{Y: 1}},
		{"wall to the east", expr.Vec3{X: 1}, expr.Vec3{X: -1}, expr.Vec3{Y: 1}},
		{"floor ahead", normalize(expr.Vec3{Y: -1, Z: 1}), expr.Vec3{Y: 1}, expr.Vec3{Z: 1}},
		{"floor to the west", normalize(expr.Vec3{X: -1, Y: -2}), expr.Vec3{Y: 1}, expr.Vec3{X: -1}},
	} {
		p := (&spray{hit: true, point: expr.Vec3{X: 1, Y: 2, Z: 3}, normal: c.normal, dir: c.dir}).Payload()
		aim, normal := unpack(p["v0"], p["v1"]), unpack(p["v5"], p["v6"])
		if !near(aim, normalize(c.dir)) {
			t.Errorf("%s: aim %v, want %v", c.name, aim, normalize(c.dir))
		}
		if !near(normal, c.normal) {
			t.Errorf("%s: normal %v, want %v", c.name, normal, c.normal)
		}
		// The client's Z (0x98AC85), the image's down: normalize(normalize(aim × Y) × normal).
		z := normalize(cross(normalize(cross(aim, expr.Vec3{Y: 1})), normal))
		if up := (expr.Vec3{X: -z.X, Y: -z.Y, Z: -z.Z}); !near(up, c.up) {
			t.Errorf("%s: up %v, want %v", c.name, up, c.up)
		}
	}
}
