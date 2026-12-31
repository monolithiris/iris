// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// rampFloor is a floor whose height ahead of the feet is the probe's: Brigitte's raised shield on the Practice ramp.
type rampFloor struct {
	up float64
}

func (f rampFloor) RayHit(origin, direction [3]float64, length float64, category int, ignore func(normal [3]float64) bool) (driver.Hit, bool) {
	return driver.Hit{Distance: origin[1] - f.up}, true
}

// Catches: STUConfigVarGroundPitch answered with the true arcsine. The client's per point calls its polynomial:
// live (bb1, OW174_GROUNDPROBE, Practice ramp (54.3,-1.89,10.4) yaw -7284) a hit 0.078667 up over a length 0.754114 answered
// -5.382153 degrees, 0.148695 over 1.010995 -7.787367, 0.364975 over 1.543765 -13.2329; math.Asin gives -5.988, -8.458, -13.675,
// which left Brigitte's raised shield 0.6 degrees off the client's on a ramp (+0x40) and 1 unit off on a flat floor 1 mm over her feet.
func TestTheGroundPitchIsTheClientsArcsine(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ ahead, up, want float64 }{
		{0.75, 0.078667, -5.382153},
		{1, 0.148695, -7.787367},
		{1.5, 0.364975, -13.2329},
	} {
		const body uint32 = 0x80000300
		w := driver.NewBodyWorld(0, 0, body, nil)
		w.Collision = rampFloor{up: c.up}
		w.Origin, w.Facing = &expr.Vec3{}, &[2]int{}
		inst := fx4Instance(t, w, body)
		got, ok := w.Fact(stuname.STUConfigVarGroundPitch, body, expr.Config{"$": stuname.STUConfigVarGroundPitch,
			stuname.M_offset_BD631144: data.Object{"$": "STUConfigVarVec3", "m_value": data.Object{"X": 0.0, "Y": 2.0, "Z": c.ahead}},
			"m_height":                data.Object{"$": "STUConfigVarFloat", "m_value": 3.0}}, inst)
		if !ok || math.Abs(expr.Float(got)-c.want) > 0.0005 {
			t.Errorf("%.2f m ahead, %.3f up: %v %v, want %v", c.ahead, c.up, got, ok, c.want)
		}
	}
}
