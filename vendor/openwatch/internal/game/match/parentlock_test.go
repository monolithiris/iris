// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
)

// Catches: a view lock's yaw kept in the world while its body rides a turning carrier. The client keeps the parent the lock last
// saw and its angle and, when the parent is new, moves the
// lock's yaw by kept angle less the new one; the lock's yaw is the angle plus that. So a lock read at its begin only turns with
// the carrier from the angle it had at the boarding, and one read at every call stays where its values put it.
func TestAViewLockTurnsWithItsBodysParent(t *testing.T) {
	t.Parallel()
	for _, deg := range []float64{0, 30, -120, 179} {
		r := deg * math.Pi / 180
		q := props.Quat{0, float32(math.Sin(r / 2)), 0, float32(math.Cos(r / 2))}
		if got := forwardYaw(q); math.Abs(got-r) > 1e-5 {
			t.Errorf("a turn of %v degrees about y: forward yaw %v, want %v", deg, got, r)
		}
	}
	s, p := botScene(t, chargeHero)
	s.drive(0.1, actor{p, steady(input{})})
	s.drive(0.1, actor{p, steady(input{buttons: btnShift})})
	state := firstOn(p.bodyScript.Comp, lockClass)
	if state == nil {
		t.Fatal("Charge's view lock is not on")
	}
	beginOnly := data.Truthy(state.Node.Fields["m_behavior"])
	limit := p.mover.PitchLimit()
	k := &kitView{}
	base := k.lock(p.bodyScript.Comp, limit, 0, 0).Yaw
	if y := k.lock(p.bodyScript.Comp, limit, 7, 0.5).Yaw; math.Abs(y-base) > 1e-6 {
		t.Fatalf("boarding a parent at 0.5 rad: lock yaw %v, want the world's %v", y, base)
	}
	y := k.lock(p.bodyScript.Comp, limit, 7, 0.8).Yaw
	want := base
	if beginOnly {
		want = base + 0.3 // turned with the parent
	}
	if math.Abs(y-want) > 1e-5 {
		t.Fatalf("parent turned to 0.8 rad (lock read at begin only %v): lock yaw %v, want %v", beginOnly, y, want)
	}
	t.Logf("Charge lock read at begin only: %v; yaw %v -> %v", beginOnly, base, y)
}
