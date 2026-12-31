// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/contacts"
)

// Catches: a state next to another character's body not marked NearBody, so the owner's records go on replaying the client's
// contact (correction.OwnRecord). A body 1 m away, a map shape and no obstacle leave it unmarked.
func TestASnapshotNextToACharacterIsNearBody(t *testing.T) {
	t.Parallel()
	m := testMover()
	other := func(x float32) contacts.Obstacle {
		o := m.Capsule()
		o.A[0] += x
		o.B[0] += x
		return o
	}
	if m.Snapshot(1).NearBody {
		t.Fatal("no other body: NearBody")
	}
	gap := 2 * m.Capsule().Radius
	m.SetObstacles([]contacts.Obstacle{other(gap + 0.05)})
	if !m.Snapshot(2).NearBody {
		t.Fatal("a body 5 cm away: not NearBody")
	}
	m.SetObstacles([]contacts.Obstacle{other(gap + 1)})
	if m.Snapshot(3).NearBody {
		t.Fatal("a body 1 m away: NearBody")
	}
	shape := other(gap)
	shape.Shape = &contacts.StaticShape{}
	m.SetObstacles([]contacts.Obstacle{shape})
	if m.Snapshot(4).NearBody {
		t.Fatal("a shape of the map: NearBody")
	}
}
