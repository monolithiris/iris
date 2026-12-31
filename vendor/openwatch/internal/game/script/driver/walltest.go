// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/nodes"
)

// WallProgress implements nodes.WallTester: the body's own mover runs the trial;
// another entity's test, or one while the map loads, is not known and writes nothing. After commit
// c6a7e5c6 (driver/physics.go WallAhead).
func (w *BodyWorld) WallProgress(q nodes.WallQuery) (float64, bool) {
	if w.WallAhead == nil || q.Entity != w.body {
		return 1, false
	}
	return w.WallAhead(mover.WallTrial{
		Direction: [3]float64{q.Direction.X, q.Direction.Y, q.Direction.Z}, HasDirection: q.HasDirection,
		Reach: q.Reach, Steps: q.Steps, Slide: q.Slide, NoBodies: w.AIValues != nil && !w.Played,
	})
}
