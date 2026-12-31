// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// constants evaluates the test packages' fields: a number is a constant, a vector a position, "owner" an entity.
func constants(cfg any) expr.Value {
	switch v := cfg.(type) {
	case float64:
		return expr.F32(v)
	case Vec:
		return expr.Vec3{X: v[0], Y: v[1], Z: v[2]}
	case string:
		return expr.Entity{ID: 7}
	}
	return nil
}

func knockRing(radius, push, lift float64) data.Object {
	return data.Object{"m_radius": radius, stuname.M_knockbackLateralScalar: push, stuname.M_knockbackVerticalScalar: lift}
}

func nearVec(a, b Vec) bool {
	return math.Abs(a[0]-b[0]) < 1e-4 && math.Abs(a[1]-b[1]) < 1e-4 && math.Abs(a[2]-b[2]) < 1e-4
}

// Catches: a package's m_knockbackMinVerticalImpulse read as the lift
// and a package whose push and lift are both 0 pushing.
func TestAPackagesM583C208BIsTheLeastVerticalSpeed(t *testing.T) {
	t.Parallel()
	if k := knockRecord(constants, data.Object{stuname.M_knockbackMinVerticalImpulse: 6.0, stuname.M_knockbackSourcePosition: Vec{}}); k.gives() {
		t.Fatalf("a package with a floor and no push or lift pushes: %+v", k)
	}
	k := knockRecord(constants, data.Object{stuname.M_knockbackLateralImpulse: 10.0, stuname.M_knockbackMinVerticalImpulse: 6.0, stuname.M_knockbackSourcePosition: Vec{},
		"m_knockbackRings": data.List{knockRing(5, 1, 1)}})
	if k.Lift != 0 || k.MinUp != 6 || !k.gives() {
		t.Fatalf("the record is %+v, want lift 0 and floor 6", k)
	}
	v, ok := k.velocity(k.Centre, Target{Feet: Vec{2, 0, 0}, Height: 1.8, Radius: 0.4}, Vec{})
	if !ok || !nearVec(v, Vec{10, 6, 0}) {
		t.Fatalf("the push is %v, want (10, 6, 0)", v)
	}
}

// Catches: a push whose vertical part is the lift straight up, not the lift along the direction from the centre to 0.2 m over
// the closest point of the body's axis.
func TestAPushAimsAtTheBodysAxis(t *testing.T) {
	t.Parallel()
	k := knockRecord(constants, data.Object{stuname.M_knockbackLateralImpulse: 4.0, stuname.M_knockbackVerticalScalar: 10.0, stuname.M_knockbackSourcePosition: Vec{},
		"m_knockbackRings": data.List{knockRing(10, 1, 1)}})
	// The axis runs from 0.6 to 1.8 m over the feet at (3, 0, 0): the closest point to the centre is (3, 0.6, 0), the aim
	// (3, 0.8, 0).
	v, ok := k.velocity(Vec{}, Target{Feet: Vec{3, 0, 0}, Height: 1.8, Radius: 0.4}, Vec{})
	up := 10 * 0.8 / math.Hypot(3, 0.8)
	if !ok || !nearVec(v, Vec{4, up, 0}) {
		t.Fatalf("the push is %v, want (4, %v, 0)", v, up)
	}
	if _, ok := k.velocity(Vec{}, Target{Feet: Vec{12, 0, 0}, Height: 1.8, Radius: 0.4}, Vec{}); ok {
		t.Fatal("a body past the last ring was pushed")
	}
}

// Catches: a package whose centre is an entity (GetOwner, 21 of the install's 49 centres) pushing nobody.
func TestAPackageCentredOnAnEntityPushes(t *testing.T) {
	t.Parallel()
	k := knockRecord(constants, data.Object{stuname.M_knockbackLateralImpulse: 4.0, stuname.M_knockbackSourcePosition: "owner"})
	if k.CentreEntity != 7 || !k.gives() {
		t.Fatalf("the record is %+v, want the centre entity 7", k)
	}
}

// Catches: a top speed (m_knockbackMaximumVelocity) not held against the body's velocity along the push.
func TestAPushIsHeldToItsTopSpeedLessTheBodysOwn(t *testing.T) {
	t.Parallel()
	k := knockRecord(constants, data.Object{stuname.M_knockbackLateralImpulse: 10.0, stuname.M_knockbackMaximumVelocity: 5.0, stuname.M_knockbackSourcePosition: Vec{}})
	v, ok := k.velocity(Vec{}, Target{Feet: Vec{3, 0, 0}, Height: 1.8, Radius: 0.4}, Vec{2, 0, 0})
	if !ok || !nearVec(v, Vec{3, 0, 0}) {
		t.Fatalf("the push is %v, want (3, 0, 0)", v)
	}
}
