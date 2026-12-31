// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "openwatch/internal/game/mover"

// The world's side of the eye offset state STUStatescriptStateOverrideCharacterHeight (nodes/mover_params.go), after commit
// c6a7e5c6 (driver/engine_state.go SetMoverParam).

// SetEyeOffset implements nodes.EyeOffsetWorld: the body's own mover takes the offset; another entity's is not known here.
func (w *BodyWorld) SetEyeOffset(entity uint32, offset float64) bool {
	if w.EyeOffset == nil || entity != w.body {
		return false
	}
	w.EyeOffset(offset)
	return true
}

// PushInput hangs the Push states' push on the body's mover (nodes.InputPushWorld); false for another entity or without a mover.
func (w *BodyWorld) PushInput(entity uint32, push mover.InputPush) bool {
	if w.InputPush == nil || entity != w.body {
		return false
	}
	w.InputPush(push)
	return true
}
