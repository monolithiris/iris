// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import "testing"

// A projectile whose volley has no lifetime (m_projectileLifetime 0 or null: Symmetra's sentry 0x157E n27, Ana's 0x0BDD
// n12) is not ended by time: the client's Projectile_ClampLifetimeRange cuts the step by the lifetime only when it
// is 1.1920929e-07 or more. Catches: the hand 5 s a 0 lifetime was turned into (combat launch); a NaN clock on a stick fuse.
func TestAProjectileWithNoLifetimeIsNotEndedByTime(t *testing.T) {
	t.Parallel()
	if s := (Flight{Lifetime: 2}).Seconds(); s != 2 {
		t.Fatalf("a 2 s lifetime flies %v s", s)
	}
	r := &Rocket{Left: (Flight{}).Seconds(), Velocity: Vec{0, 0, 10}, Speed: 10}
	for tick := 0; tick < int(10/Tick); tick++ { // 10 s: past the old 5 s
		m := r.plan()
		if m.ends {
			t.Fatalf("a projectile with no lifetime ends by time at %.2f s", float64(tick)*Tick)
		}
		r.Left -= Tick * m.fraction
	}
}

// Catches: an instant volley (Flight.Instant) that flies on: its one step is its range, in seconds of its velocity, and it ends there. The
// Detonator's blast 0x0DA4 n41 has range 0.
func TestAnInstantProjectileEndsWithItsFirstStep(t *testing.T) {
	t.Parallel()
	for _, reach := range []float64{0, 30} {
		f := Flight{Instant: true, Range: reach}
		r := &Rocket{Left: f.Seconds(), Velocity: Vec{0, 0, 1}, Speed: 1, Flight: f}
		if m := r.plan(); !m.ends || m.length != reach {
			t.Errorf("range %v: the first step is %v m and ends the flight: %v", reach, m.length, m.ends)
		}
	}
}
