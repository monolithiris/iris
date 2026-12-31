// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"math"
	"strconv"

	"openwatch/internal/game/stu/stuname"
)

// TimeTextClass is STUConfigVarStringTime {m_time time, m_useLessThan10sCountDown tenths}.: the time is m_time (unset 0.0,
// ) and the flag m_useLessThan10sCountDown. Under 10 s (= 10.0,
//
// "|Rfn %1$s:F1;": one decimal place. Otherwise the time cut toward zero as an integer
// . The result is a string value (PROVEN; the F1 rounding half away from zero is a HYPOTHESIS).
const TimeTextClass = stuname.STUConfigVarStringTime

func timeText(o Config, ctx Context) string {
	t := 0.0
	if o[stuname.M_time] != nil {
		t = Float(Evaluate(o[stuname.M_time], ctx))
	}
	tenths := true
	if o[stuname.M_useLessThan10sCountDown] != nil {
		tenths = Truthy(Evaluate(o[stuname.M_useLessThan10sCountDown], ctx))
	}
	t = float64(float32(t))
	if t < 10 && tenths {
		return strconv.FormatFloat(math.Round(t*10)/10, 'f', 1, 64)
	}
	return strconv.FormatInt(int64(t), 10)
}
