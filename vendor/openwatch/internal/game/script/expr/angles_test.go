// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// anglesVars answers one instance variable.
type anglesVars struct {
	expr.BaseContext
	vars map[int]expr.Value
}

func (v anglesVars) Var(scope, id int) expr.Value { return v.vars[id] }

// STUConfigVarGetYawPitchFromFacingVec answers the yaw and pitch in degrees of the direction m_facingVec, as its client evaluator does:
// yaw atan2(x, z), pitch asin(-y) (down positive, as an aim's STUConfigVarGetEntityPitch), z 0; a zero vector, or one that cannot be
// evaluated, is the evaluator's default (0, 0, 1), so (0, 0). Unanswered, the ball's Fireball cone (0x1203 n58) had no axis
// of its own and caught nothing. After commit 91cb23aa.
func TestTheAnglesOfADirectionAreItsYawAndItsPitchDownInDegrees(t *testing.T) {
	t.Parallel()
	const velocity = 7
	s3 := 1 / math.Sqrt(3)
	for _, c := range []struct {
		in         expr.Value
		yaw, pitch float64
	}{
		{expr.Vec3{X: 1}, 90, 0},
		{expr.Vec3{X: -3}, -90, 0},
		{expr.Vec3{Z: -20}, 180, 0},
		{expr.Vec3{X: 16, Z: 16}, 45, 0},
		{expr.Vec3{Y: -5}, 0, 90},
		{expr.Vec3{Y: 2}, 0, -90},
		{expr.Vec3{X: s3, Y: s3, Z: s3}, 45, -35.26439},
		{expr.Vec3{}, 0, 0},
		{nil, 0, 0},
	} {
		ctx := anglesVars{BaseContext: expr.BaseContext{R: expr.NewRand(1), W: &expr.Warner{}, N: scripttest.Names()},
			vars: map[int]expr.Value{velocity: c.in}}
		dynamic := expr.Config{"$": "STUConfigVarDynamic", "m_identifier": velocity, stuname.M_global: 0}
		got, ok := expr.Evaluate(expr.Config{"$": stuname.STUConfigVarGetYawPitchFromFacingVec, stuname.M_facingVec: dynamic}, ctx).(expr.Vec3)
		if !ok || math.Abs(got.X-c.yaw) > 1e-4 || math.Abs(got.Y-c.pitch) > 1e-4 || got.Z != 0 {
			t.Errorf("the angles of %v are %v, want (%v, %v, 0)", c.in, got, c.yaw, c.pitch)
		}
	}
}

// STUConfigVarRotateVectorByDegrees turns the point m_vec by m_degrees degrees about the pivot m_pivotPos around the axis m_rotationAxis, as its
// client evaluator does (rotatedAbout): Mei's Ice Wall 0x622 n150 turns her level forward by -90 degrees around
// y. A point that is not there is (0, 0, 1), a pivot that is not there (0, 0, 0), an axis past 2 leaves the point.
func TestAPointTurnsAboutAPivotAroundOneAxis(t *testing.T) {
	t.Parallel()
	const point, pivot = 3192, 3193
	float := func(v float64) expr.Config { return expr.Config{"$": "STUConfigVarFloat", "m_value": v} }
	dynamic := func(id int) expr.Config {
		return expr.Config{"$": "STUConfigVarDynamic", "m_identifier": id, stuname.M_global: 0}
	}
	for _, c := range []struct {
		name   string
		cfg    expr.Config
		at, by expr.Value
		want   expr.Vec3
	}{
		{"Ice Wall n150: x around y by -90", expr.Config{stuname.M_vec: dynamic(point), stuname.M_degrees: float(-90), stuname.M_rotationAxis: 1}, expr.Vec3{X: 1}, nil, expr.Vec3{Z: 1}},
		{"z around y by -90", expr.Config{stuname.M_vec: dynamic(point), stuname.M_degrees: float(-90), stuname.M_rotationAxis: 1}, expr.Vec3{Z: 1}, nil, expr.Vec3{X: -1}},
		{"y around x by 90", expr.Config{stuname.M_vec: dynamic(point), stuname.M_degrees: float(90), stuname.M_rotationAxis: 0}, expr.Vec3{Y: 1}, nil, expr.Vec3{Z: 1}},
		{"x around z by 90", expr.Config{stuname.M_vec: dynamic(point), stuname.M_degrees: float(90), stuname.M_rotationAxis: 2}, expr.Vec3{X: 1}, nil, expr.Vec3{Y: 1}},
		{"about a pivot", expr.Config{stuname.M_vec: dynamic(point), stuname.M_pivotPos: dynamic(pivot), stuname.M_degrees: float(180), stuname.M_rotationAxis: 1}, expr.Vec3{X: 2, Y: 5}, expr.Vec3{X: 1}, expr.Vec3{Y: 5}},
		{"no point", expr.Config{stuname.M_degrees: float(90), stuname.M_rotationAxis: 1}, nil, nil, expr.Vec3{X: 1}},
		{"no angle", expr.Config{stuname.M_vec: dynamic(point), stuname.M_rotationAxis: 1}, expr.Vec3{X: 4}, nil, expr.Vec3{X: 4}},
		{"axis 3", expr.Config{stuname.M_vec: dynamic(point), stuname.M_degrees: float(90), stuname.M_rotationAxis: 3}, expr.Vec3{X: 4}, nil, expr.Vec3{X: 4}},
	} {
		ctx := anglesVars{BaseContext: expr.BaseContext{R: expr.NewRand(1), W: &expr.Warner{}, N: scripttest.Names()},
			vars: map[int]expr.Value{point: c.at, pivot: c.by}}
		c.cfg["$"] = stuname.STUConfigVarRotateVectorByDegrees
		got, ok := expr.Evaluate(c.cfg, ctx).(expr.Vec3)
		if !ok || math.Abs(got.X-c.want.X) > 1e-5 || math.Abs(got.Y-c.want.Y) > 1e-5 || math.Abs(got.Z-c.want.Z) > 1e-5 {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
