// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/nodes"
)

var _ mapobjs.BlastHost = objectHost{}

// Blast is a map object's PhysicsExplosion blast (mapobjs.BlastHost): it pushes the physics props and breaks the breakable props
// in its radius as the bodies' and the mode entity's blasts do (blastProps): an arrival door's own kick (0xF65 n30, level 10) breaks
// its level-10 zone so.
func (h objectHost) Blast(_ *mapobjs.Runner, e nodes.Explosion) { h.m.blastProps(e) }
