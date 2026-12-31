// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/world"
)

// The roll's block goes into the snapshot the owner's client predicts (state +0xD4, flag mover.flags.roll set by the activation
// and cleared by the deactivation): the five values of the configuration in the block's order, the glide byte
// and the activation's armed hit; none once the roll is taken away.
func TestTheSnapshotCarriesTheRollsBlockWhileHung(t *testing.T) {
	m := testMover()
	if s := m.Snapshot(1); s.Rolling != nil {
		t.Fatalf("no roll hung: block %+v", s.Rolling)
	}
	m.SetRoll(&testRoll, [3]int{1, 174, 1})
	want := world.RollBlock{Values: [5]float64{0.3, 1, 30, 5, 0.5}, Glide: true, Armed: true}
	if s := m.Snapshot(2); s.Rolling == nil || *s.Rolling != want {
		t.Fatalf("hung roll: block %+v, want %+v", s.Rolling, want)
	}
	m.SetRoll(nil, [3]int{})
	if s := m.Snapshot(3); s.Rolling != nil {
		t.Fatalf("roll taken away: block %+v", s.Rolling)
	}
}
