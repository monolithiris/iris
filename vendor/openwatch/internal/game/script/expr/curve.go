// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import "openwatch/internal/game/script/data"

// CompiledCurve reads the paired keys of an authored STUAnimCurve.
func CompiledCurve(curve any) (times, values Array) {
	compiled := data.Obj(data.Obj(curve)["m_compiled"])
	timeKeys := data.Lst(compiled["m_timeKeys"])
	valueKeys := data.Lst(compiled["m_valueKeys"])
	if len(timeKeys) == 0 || len(timeKeys) != len(valueKeys) {
		return nil, nil
	}
	times, values = make(Array, len(timeKeys)), make(Array, len(valueKeys))
	for i := range timeKeys {
		times[i], values[i] = data.Float(timeKeys[i]), data.Float(valueKeys[i])
	}
	return times, values
}

// SampleCurve interpolates between compiled keys and holds their endpoints.
// Times and values must contain the same nonzero number of keys.
func SampleCurve(at float64, times, values Array) float64 {
	from, low := Float(times[0]), Float(values[0])
	if at <= from {
		return low
	}
	for i := 1; i < len(times); i++ {
		to, high := Float(times[i]), Float(values[i])
		if at <= to {
			return low + (high-low)*(at-from)/(to-from)
		}
		from, low = to, high
	}
	return low
}
