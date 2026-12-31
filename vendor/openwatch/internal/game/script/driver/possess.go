// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "openwatch/internal/game/script/nodes"

// Possess implements nodes.Possession: Possessions, the match's record, hears whom a possession state lets control or view an
// entity. Without it nothing happens.
func (w *BodyWorld) Possess(player, body uint32, control, primary bool) {
	if w.Possessions != nil {
		w.Possessions.Possess(player, body, control, primary)
	}
}

// Release implements nodes.Possession: the state that gave the control or the view has ended.
func (w *BodyWorld) Release(player, body uint32, control bool) {
	if w.Possessions != nil {
		w.Possessions.Release(player, body, control)
	}
}

var _ nodes.Possession = (*BodyWorld)(nil)
