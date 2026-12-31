// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import "testing"

// A resync to a recorded pose (the playtest replay, s148) moves the feet but keeps the speed and the fall the body is in, where
// Relocate starts both again: the replay's Meteor Strike landed alive on the Practice Range's slab after a resync mid-fall.
func TestAResyncKeepsTheSpeedAndTheFall(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.stoodY, m.hasStood, m.drop = 2, true, 1.5
	m.Velocity = [3]float64{8, 0, -14}
	m.Resync([3]float64{30, -10, -5})
	if !near(m.Position, [3]float64{30, -10, -5}) || m.Velocity != [3]float64{8, 0, -14} || !m.hasStood || m.stoodY != 2 || m.drop != 1.5 {
		t.Fatalf("after Resync: pos %v v %v stood %v at %v drop %v", m.Position, m.Velocity, m.hasStood, m.stoodY, m.drop)
	}
	m.Relocate([3]float64{30, -10, -5})
	if m.Velocity != ([3]float64{}) || m.hasStood || m.drop != 0 {
		t.Fatalf("Relocate kept the motion: v %v stood %v drop %v", m.Velocity, m.hasStood, m.drop)
	}
}
