// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/roles"
)

// Catches: the ground probe skipping a character the solve outranks. The probe's query takes only its filter's category,
// include and group words, no priority, so a body of rank 100 (the slam's mod 37) still stands
// on an enemy's head while its move passes through the enemy.
func TestTheGroundProbeMeetsACharacterTheSolveOutranks(t *testing.T) {
	t.Parallel()
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{0, 3, 0}, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
	other := ms.StandingCapsule(m.Data(), [3]float64{0, 0, 0})
	m.SetObstacles([]contacts.Obstacle{other})
	m.setRank([]*Mod{{Index: rankMod, Op: OpSet, Value: 100}})
	m.engineBody().SetObstacles(m.bodiesToMeet())
	if n := len(m.bodiesToMeet()); n != 0 {
		t.Fatalf("rank 100: the solve meets %d characters, want 0", n)
	}
	if g, ok := m.obstacleGround(0, 0, 5, -1); !ok || g.Y < 1 {
		t.Fatalf("rank 100: the enemy's head is no ground (%v, y %.3f)", ok, g.Y)
	}
}
