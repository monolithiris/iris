// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"math"
	"testing"

	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

// Catches: TrackTargets' distance list (#9326 of Meteor Strike, live 0x4055F0BB client, 0x4055F0BC server) one float32 step
// off. The client's candidate test measures in float32: the centre's height clamped into the body's line
// (: low min(r, h*0.5), high max(h-r, h*0.5) over the feet), (dy*dy + dx*dx) + dz*dz,
// the root, less the radius, at least 0.
func TestTargetDistancesAreTheClientsFloat32Steps(t *testing.T) {
	t.Parallel()
	root := func(x float32) float32 {
		y := contacts.RsqrtEstimate(x)
		return float32(x * float32(float32(3-float32(x*float32(y*y)))*float32(y*0.5)))
	}
	want := func(feet, centre [3]float32, r, h float32) float32 {
		low, high := float32(min(r, float32(h*0.5))+feet[1]), float32(max(float32(h-r), float32(h*0.5))+feet[1])
		y := max(min(centre[1], high), low)
		dx, dy, dz := float32(feet[0]-centre[0]), float32(y-centre[1]), float32(feet[2]-centre[2])
		return max(float32(root(float32(float32(float32(dy*dy)+float32(dx*dx))+float32(dz*dz)))-r), 0)
	}
	f64 := func(v [3]float32) [3]float64 { return [3]float64{float64(v[0]), float64(v[1]), float64(v[2])} }
	for _, c := range []struct {
		name         string
		feet, centre [3]float32
		r, h         float32
	}{
		{"level with the line", [3]float32{10.5, 0.08, 2.5}, [3]float32{13.2, 1, 1.1}, 0.4, 1.8},
		{"above a short body", [3]float32{0, 0, 0}, [3]float32{1, 2, 0}, 0.5, 0.6}, // its line is the one point h*0.5 up
	} {
		w := &tableWorld{facts: map[uint32]Facts{
			7: {Entity: 7},
			8: {Entity: 8, Position: f64(c.feet), Radius: float64(c.r), Height: float64(c.h)},
		}}
		centre := expr.Vec3{X: float64(c.centre[0]), Y: float64(c.centre[1]), Z: float64(c.centre[2])}
		a := &tableAsker{w: w, entity: 7, vars: map[int]expr.Value{1: centre}}
		fields := data.Object{centreField: map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 1, "m_global": 0}}
		got := Distances(w, fields, a, []uint32{8})
		if exp := want(c.feet, c.centre, c.r, c.h); math.Float32bits(float32(got[0])) != math.Float32bits(exp) || got[0] != float64(exp) {
			t.Errorf("%s: distance %v (%#x), want the client's %v (%#x)", c.name, got[0], math.Float32bits(float32(got[0])), exp,
				math.Float32bits(exp))
		}
	}
}
