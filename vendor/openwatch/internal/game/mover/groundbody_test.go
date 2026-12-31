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

// Catches: the ground probe standing a body on a team mate's head. The client's probe filter includes only the other
// team's category, so an ally's body under the feet is no ground (its contact alone holds the two apart); an enemy's is.
func TestTheGroundProbeStandsOnAnEnemysHeadNotAnAllys(t *testing.T) {
	t.Parallel()
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	for _, friendly := range []bool{false, true} {
		m := ms.New([3]float64{0, 3, 0}, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
		other := ms.StandingCapsule(m.Data(), [3]float64{0, 0, 0})
		other.Friendly = friendly
		m.SetObstacles([]contacts.Obstacle{other})
		m.engineBody().SetObstacles(m.bodiesToMeet())
		g, ok := m.obstacleGround(0, 0, 5, -1)
		if friendly && ok {
			t.Errorf("an ally's head is ground at y %.3f", g.Y)
		}
		if !friendly && (!ok || g.Y < 1) {
			t.Errorf("an enemy's head is no ground (%v, y %.3f)", ok, g.Y)
		}
		if n := len(m.groundShapes()); friendly != (n == 0) {
			t.Errorf("friendly %v: the disc meets %d bodies", friendly, n)
		}
	}
}
