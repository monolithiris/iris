// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
)

// aiSight is how far a bot's AI looks for an enemy, in metres: the stand-in default for a perception radius the data does not
// name (botengage.go). INFERRED.
const aiSight = 40.0

func unitDist(a, b [3]float64) float64 {
	return math.Sqrt(sq(a[0]-b[0]) + sq(a[1]-b[1]) + sq(a[2]-b[2]))
}

// aimAt is the (yaw, pitch) in s16 units that looks from one point at another: forward is (sin yaw, 0, cos yaw), and
// the pitch is positive looking down.
func aimAt(from, to [3]float64) (yaw, pitch float64) {
	dx, dy, dz := to[0]-from[0], to[1]-from[1], to[2]-from[2]
	yaw = math.Atan2(dx, dz) * 65536 / (2 * math.Pi)
	pitch = -math.Atan2(dy, math.Hypot(dx, dz)) * 65536 / (2 * math.Pi)
	return yaw, pitch
}
