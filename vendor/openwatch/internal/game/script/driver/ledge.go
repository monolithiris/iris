// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/mover"
	"openwatch/internal/game/stu/stuname"
)

// LedgeFields are the ledge state's fields as the client's configuration 0xd28ce0 takes them, 0 for one the node does not
// have. m_out_LedgePosition, m_out_LedgeYaw and m_out_LedgeStartHeight are left out: the state writes those.
func (l ControllerState) LedgeFields() mover.LedgeFields {
	fields := l.state.Node.Fields
	return mover.LedgeFields{
		FanAngle:   l.number(fields, stuname.M_searchAngleDegrees),
		ReachExtra: l.number(fields, stuname.M_findWallDistance),
		WallAngle:  l.number(fields, stuname.M_minSlopeDegrees),
		HeightDrop: l.number(fields, stuname.M_searchHeightMin),
		Headroom:   l.number(fields, stuname.M_searchHeightMax),
		TopReach:   l.number(fields, stuname.M_searchDepth),
		Speed:      l.number(fields, stuname.M_climbSpeed),
	}
}
