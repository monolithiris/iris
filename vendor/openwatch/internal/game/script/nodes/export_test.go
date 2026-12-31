// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/runtime"

	"openwatch/internal/game/stu/stuname"
)

// MissionOf runs a mission task list's activation or release for the tests and reports whether
// the state is one, whether it is activated afterwards and whether it made its child.
func MissionOf(s *runtime.State, activate bool) (isMission, active, child bool) {
	m, ok := s.H.(*missionTaskList)
	if !ok {
		return false, false, false
	}
	if activate {
		m.activate()
	} else {
		m.release()
	}
	return true, m.active, m.child != nil
}

// IsTurretStage reports whether the state runs the Turret stage model.
func IsTurretStage(s *runtime.State) bool { _, ok := s.H.(*turretStage); return ok }

// LogicalButtonState reports whether the state runs the LogicalButton model, whether it is down and its early-press window
// (m_earlyPressDuration) in ms.
func LogicalButtonState(s *runtime.State) (ok, down bool, earlyMS int) {
	b, ok := s.H.(*logicalButton)
	if !ok {
		return false, false, 0
	}
	if f := b.Field(stuname.M_earlyPressDuration); f != nil {
		earlyMS = secondsToMS(b.Evaluate(f, false))
	}
	return true, b.down, earlyMS
}

// LogicalButtonButton is the LogicalButton state's button.
func LogicalButtonButton(s *runtime.State) (int, bool) {
	b, ok := s.H.(*logicalButton)
	if !ok {
		return 0, false
	}
	return b.buttonID(), true
}

// PressCount is how many presses the ability holds in its list.
func (a *Ability) PressCount() int { return len(a.presses) }

// EarlyPressInside is the LogicalButton begin's early-press compare.
func EarlyPressInside(elapsedMS int, seconds float64) bool {
	return earlyPressInside(elapsedMS, seconds)
}
