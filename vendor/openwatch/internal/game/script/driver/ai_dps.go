// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "openwatch/internal/game/script/expr"

const (
	dpsJoinClass  = "STUStatescriptStateAIJoinDPSFamily"
	dpsCurveClass = "STUStatescriptStateAIDPSFalloffCurve"
	dpsScaleClass = "STUStatescriptStateAIScaleDesiredDPS"
)

// DPSFamily is the active membership of the controller, or zero when no
// membership exists. The mission graph supplies the family's desired DPS.
func (e *AIEngine) DPSFamily() uint64 {
	for i := len(e.order) - 1; i >= 0; i-- {
		s := e.on[e.order[i]]
		if s.Class == dpsJoinClass {
			if family, ok := s.Read("m_familyIdentifier", 0, nil).(expr.Asset); ok {
				return family.GUID
			}
		}
	}
	return 0
}

// DPSScale applies the graph's compiled curve over the authored range and any
// active scalar. Linear interpolation reconstructs the server's curve query.
func (e *AIEngine) DPSScale(distance float64) float64 {
	scale := 1.0
	for _, key := range e.order {
		s := e.on[key]
		switch s.Class {
		case dpsCurveClass:
			r := expr.Float(s.Read("m_maxRange", 0, nil))
			times, _ := s.Fields["m_timeKeys"].(expr.Array)
			values, _ := s.Fields["m_valueKeys"].(expr.Array)
			if r > 0 && len(times) > 0 && len(times) == len(values) {
				scale *= expr.SampleCurve(distance/r, times, values)
			}
		case dpsScaleClass:
			if factor := s.Read("m_scalar", 0, nil); factor != nil {
				scale *= expr.Float(factor)
			}
		}
	}
	return scale
}
