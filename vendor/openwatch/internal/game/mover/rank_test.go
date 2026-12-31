// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/contacts"
)

// Catches: mod 37 (the collision rank: the slam's 0B27 n166 sets 100 for 0.6 s) left out, so a slamming body was stopped by the
// characters it passes through in the client. The recompute rounds the slot half away from zero to a short
// and hands it to the physics body only when it changed: the body then skips characters below it, never
// a map shape, and the rank's end sets the word back to 0 over an earlier Set priority.
func TestARankModLiftsTheBodyOverLowerCharactersUntilItEnds(t *testing.T) {
	t.Parallel()
	for v, want := range map[float64]int16{0: 0, 100: 100, 2.5: 3, -2.5: -3, 99.4: 99, -0.4: 0} {
		if got := rankOf([]*Mod{{Index: rankMod, Op: OpSet, Value: v}}); got != want {
			t.Errorf("mod 37 set to %v: rank %d, want %d", v, got, want)
		}
	}
	m := testMover()
	other := m.Capsule()
	other.A[0] += 0.8
	other.B[0] += 0.8
	shape := other
	shape.Shape = &contacts.StaticShape{}
	m.SetObstacles([]contacts.Obstacle{other, shape})
	if got := len(m.bodiesToMeet()); got != 2 {
		t.Fatalf("equal priorities: %d obstacles met, want 2", got)
	}
	m.SetPriority(5)
	m.setRank(nil)
	if m.Priority() != 5 {
		t.Fatalf("no rank change: priority %d, want the Set priority's 5", m.Priority())
	}
	m.setRank([]*Mod{{Index: rankMod, Op: OpSet, Value: 100}})
	if m.Priority() != 100 || m.Rank() != 100 {
		t.Fatalf("rank mod 100: priority %d rank %d", m.Priority(), m.Rank())
	}
	met := m.bodiesToMeet()
	if len(met) != 1 || met[0].Shape == nil {
		t.Fatalf("rank 100: met %d obstacles, want only the map shape", len(met))
	}
	m.setRank(nil)
	if m.Priority() != 0 {
		t.Fatalf("rank mod ended: priority %d, want 0 (the rank's hand-on replaces the Set priority's)", m.Priority())
	}
	if got := len(m.bodiesToMeet()); got != 2 {
		t.Fatalf("rank ended: %d obstacles met, want 2", got)
	}
}
