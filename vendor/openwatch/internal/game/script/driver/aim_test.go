// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

// near reports whether two directions agree to float32 rounding.
func near(a, b driver.AimVec) bool {
	for i := range a {
		if math.Abs(float64(a[i]-b[i])) > 1e-6 {
			return false
		}
	}
	return true
}

// The turn as the 's makes it, each case worked by hand from its listing at one frame of 1/60 s, yaw
// rate 2 and pitch rate 12 (the Trooper's 0x11E3 n29).
func TestTheAimTurnsAsTheClientsTurn(t *testing.T) {
	const dt, yawRate, pitchRate = float32(1.0 / 60), float32(2), float32(12)
	fwd := func(yaw, pitch float64) driver.AimVec { return driver.AimForward(float32(yaw), float32(pitch)) }
	cases := []struct {
		name      string
		cur, want driver.AimVec
		out       driver.AimVec
		on        bool
	}{
		// yaw 0 toward pi/2: one step of 2/60
		{"a step of yaw", fwd(0, 0), driver.AimVec{1, 0, 0}, fwd(2.0/60, 0), false},
		// yaw 3 toward -3: |dY| = 6 > pi shifts both by k = pi (dY < 0), dY = 2pi - 6 > 0, so the yaw grows past pi
		{"the shorter way past pi", fwd(3, 0), fwd(-3, 0), fwd(3+2.0/60, 0), false},
		// -pi/2 toward pi/2: dY is pi exactly in float32, not beyond it (strict), so no shift: the yaw grows, through +z
		{"no shift at exactly pi", driver.AimVec{-1, 0, 0}, driver.AimVec{1, 0, 0}, fwd(-math.Pi/2+2.0/60, 0), false},
		// pitch steps on its own rate (12/60 = 0.2) while the yaw is already there; upward is a negative pitch
		{"pitch on its own rate", fwd(0, 0), fwd(0, -0.5), fwd(0, -0.2), false},
		// both within a step: exactly the wanted angles
		{"lands within a step", fwd(0.5, 0.1), fwd(0.51, 0.15), fwd(0.51, 0.15), true},
		// a wanted direction not of unit length (|4 - 1| >= 0.008) is the preset: the aim jumps to it
		{"a non-unit direction", fwd(0, 0), driver.AimVec{0, 0, 2}, driver.AimVec{0, 0, 2}, true},
	}
	for _, tc := range cases {
		out, on := driver.AimTurn(tc.cur, tc.want, yawRate, pitchRate, dt)
		if !near(out, tc.out) || on != tc.on {
			t.Errorf("%s: %v (on %v), want %v (on %v)", tc.name, out, on, tc.out, tc.on)
		}
	}
}

// The lead as the 's solves it, each case worked by hand from its listing (d = |P - E|, v = |V|,
// vd = v*d, a = v*v - s*s, dis = vd - d*d*a, t = (-2*vd - sqrt(dis)) / a, the point t*V + P). The crossing target is where a
// textbook solve (|D + V t| = s t: t = 1.1547) and the client's part: the client's t is (-100 - sqrt(7550)) / -75.
func TestTheLeadSolvesAsTheClientsLead(t *testing.T) {
	e := driver.AimVec{0, 0, 0}
	cases := []struct {
		name   string
		p, v   driver.AimVec
		s      float32
		point  driver.AimVec
		solved bool
	}{
		{"a still target is its own point", driver.AimVec{0, 0, 10}, driver.AimVec{}, 10, driver.AimVec{0, 0, 10}, true},
		{"a crossing target", driver.AimVec{0, 0, 10}, driver.AimVec{5, 0, 0}, 10,
			driver.AimVec{5 * float32((100+math.Sqrt(7550))/75), 0, 10}, true},
		// v = 20, s = 10, d = 10: dis = 200 - 100*300 < 0
		{"no solve below zero", driver.AimVec{0, 0, 10}, driver.AimVec{20, 0, 0}, 10, driver.AimVec{}, false},
		// v = s = 0: a = 0, dis = 0, t = 0 / 0, not finite
		{"no solve with a of zero", driver.AimVec{0, 0, 10}, driver.AimVec{}, 0, driver.AimVec{}, false},
		// v = 10.1, s = 10, d = 0.1: t = (-2.02 - sqrt(0.9899)) / 2.01, negative and used
		{"a negative t is used", driver.AimVec{0, 0, 0.1}, driver.AimVec{10.1, 0, 0}, 10,
			driver.AimVec{10.1 * float32((-2.02-math.Sqrt(1.01-0.01*2.01))/2.01), 0, 0.1}, true},
	}
	for _, tc := range cases {
		point, solved := driver.AimLeadPoint(tc.p, e, tc.v, tc.s)
		if solved != tc.solved || !nearBy(point, tc.point, 1e-4) {
			t.Errorf("%s: %v (%v), want %v (%v)", tc.name, point, solved, tc.point, tc.solved)
		}
	}
}

// The fire tolerance as the 's factory stores it: cosf of the angle, cos 10 degrees (0.98480773) when that
// is not positive; for an unset angle the factory's 10 degrees (INFERRED).
func TestTheFireToleranceIsTheFactorysCosine(t *testing.T) {
	cases := []struct {
		g    driver.Engagement
		want float32
	}{
		{driver.Engagement{}, 0.98480773},
		{driver.Engagement{Epsilon: 0.034, EpsilonSet: true}, float32(math.Cos(0.034))},
		{driver.Engagement{Epsilon: 0.5235, EpsilonSet: true}, float32(math.Cos(0.5235))},
		{driver.Engagement{Epsilon: 2, EpsilonSet: true}, 0.98480773},
	}
	for _, tc := range cases {
		if got := tc.g.AimTolerance(); got != tc.want {
			t.Errorf("%+v: %v, want %v", tc.g, got, tc.want)
		}
	}
}

// nearBy reports whether two points agree within a tolerance.
func nearBy(a, b driver.AimVec, tol float64) bool {
	for i := range a {
		if math.Abs(float64(a[i]-b[i])) > tol {
			return false
		}
	}
	return true
}

// Catches: an engaged unit's aim turned at its orientation record's rates (the Trooper's 0x11E3 n28: 4 and 12) where the client's
// aim object turns at its aim state's (n29, STUStatescriptStateAimRotate: 2 and 12).
func TestTheAimTurnsAtItsEngageStatesRates(t *testing.T) {
	names := scripttest.Names().AI()
	engine := driver.NewAIEngine(names)
	if _, _, ok := engine.AimTurnRates(); ok {
		t.Fatal("rates with no engage state on")
	}
	engine.Request(nodes.AIState{Class: "STUStatescriptStateAIOrientationBasic", Key: [3]int{1, 28},
		Fields: map[string]expr.Value{"yawRadiansPerSecond": 4.0, "pitchRadiansPerSecond": 12.0}}, true)
	engine.Request(nodes.AIState{Kind: names.Engage, Key: [3]int{1, 29},
		Fields: map[string]expr.Value{names.AimYawRate: 2.0, names.AimPitchRate: 12.0}}, true)
	if yaw, pitch, ok := engine.AimTurnRates(); !ok || yaw != 2 || pitch != 12 {
		t.Fatalf("the aim turns at %v and %v (%v), want n29's 2 and 12", yaw, pitch, ok)
	}
}
