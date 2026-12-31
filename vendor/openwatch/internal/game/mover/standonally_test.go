// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/roles"
)

// Catches: a body that comes to rest on a team mate's head. Dropped from 2.6 m onto another body's capsule, it stands on an
// enemy's head and slides down past a team mate's to the
// floor (the probe leaves out its own team's category; the soft contact pushes at most dt * 1.0 a round and clips no velocity).
func TestADroppedBodyStandsOnAnEnemysHeadAndFallsPastAnAllys(t *testing.T) {
	t.Parallel()
	for _, friendly := range []bool{false, true} {
		ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
		m := ms.New([3]float64{0, 2.6, 0}, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
		other := ms.StandingCapsule(m.Data(), [3]float64{})
		other.Friendly = friendly
		for i := 0; i < 120; i++ {
			m.SetObstacles([]contacts.Obstacle{other})
			m.Step(commands.Command{Frame: uint32(i + 1), Subframe: commands.NoSubframe}, 1.0/60, i+1)
		}
		y := m.Position[1]
		if m.Airborne() {
			t.Errorf("friendly %v: still in the air at y %.3f", friendly, y)
		}
		if friendly && y > 0.01 {
			t.Errorf("a team mate's head held the body at y %.3f, want the floor", y)
		}
		if !friendly && y < 1.5 {
			t.Errorf("an enemy's head did not hold the body: y %.3f", y)
		}
	}
}
