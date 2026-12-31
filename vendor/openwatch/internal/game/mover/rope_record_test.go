// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import "testing"

// A hung rope goes into the snapshot as its block (the record's second optional sub-structure, sent with flag 0x1000), and a
// mover with no rope has none: the owner's prediction keeps the flag from the activation to the deactivation.
func TestAHungRopeIsInTheSnapshot(t *testing.T) {
	t.Parallel()
	m := ropeMover([3]float64{0, 3, 0}, testRope([3]float64{0, 10, 0}))
	s := m.Snapshot(1)
	if s.Rope == nil || s.Rope.Status != ropeHeld || s.Rope.Length != f32(9999) {
		t.Fatalf("rope record %+v, want held with the start length 9999", s.Rope)
	}
	m.SetRope(nil, [3]int{})
	m.ropeHang(2)
	if s := m.Snapshot(2); s.Rope != nil {
		t.Fatalf("rope record %+v after the rope ended", *s.Rope)
	}
}
