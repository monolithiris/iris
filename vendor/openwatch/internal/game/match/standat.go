// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/collision"
	"openwatch/internal/game/script/expr"
)

// Where the mode's graphs may stand a body (nodes.GroundWorld: the point finder's samples, modescript.Config.Ground).
const (
	standRise    = 2.0 // metres above the point the floor may be
	standDrop    = 6.0 // metres below it
	standSlope   = 0.6 // the least up component of a floor's normal a body stands on (walkableIn's)
	standHeadway = 2.0 // metres of room a body needs over the floor
)

// standAt is the walkable floor at the point's x and z within standRise over and standDrop under it: a floor not too steep, out of
// the lethal volumes (safeGround), with a body's room over it. Without the map's collision (a world still loading, a bench with
// the flat floor) the point itself.
func (m *Match) standAt(at expr.Vec3) (expr.Vec3, bool) {
	w := m.collisionWorld()
	if w == nil {
		return at, true
	}
	g, ok := w.Ground(at.X, at.Z, at.Y+standRise, at.Y-standDrop, collision.Mover)
	if !ok || g.Normal[1] < standSlope {
		return expr.Vec3{}, false
	}
	floor := [3]float64{at.X, g.Y, at.Z}
	if !m.safeGround(floor) || !m.lineClear([3]float64{floor[0], floor[1] + 0.1, floor[2]}, [3]float64{floor[0], floor[1] + standHeadway, floor[2]}, collision.Mover) {
		return expr.Vec3{}, false
	}
	return expr.Vec3{X: floor[0], Y: floor[1], Z: floor[2]}, true
}
