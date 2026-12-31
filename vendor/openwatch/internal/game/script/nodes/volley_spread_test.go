// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// TestAVolleysSpreadProgressGrowsWithItsShots: the volley's spread progress output (slot 2, m_out_SpreadProgress; Tracer 0x16,
// Soldier 0x254 and Wrecking Ball 0x1514 bind variable 231 to it) is the client's: the random muzzle's slot 5
// min(1, (shots fired) / m_numShotsUntilMaxSpread + the progress at the start), less m_spreadProgressRecoveryBetweenShots times the share of the shot
// interval gone; another muzzle keeps the progress at the start. Fails while the output is the start value (0 here).
func TestAVolleysSpreadProgressGrowsWithItsShots(t *testing.T) {
	t.Parallel()
	random := func(shots, drop float64) string {
		m := `, "m_projectileLaunch": {"$": "STUStatescriptWeaponVolleyLaunchBasic", "m_numShotsUntilMaxSpread": ` + floatVar(shots)
		if drop > 0 {
			m += `, "m_spreadProgressRecoveryBetweenShots": ` + floatVar(drop)
		}
		return m + `}`
	}
	for _, c := range []struct {
		name   string
		muzzle string
		at     int
		want   float64
	}{
		{"first shot of three", random(3, 0), 50, 1.0 / 3},
		{"third shot of three", random(3, 0), 250, 1},
		{"past full", random(3, 0), 650, 1},
		{"drop half way to the third shot", random(3, 0.3), 150, 2.0/3 - 0.15},
		{"no shots field: full", random(0, 0), 50, 1},
		{"no random muzzle", ``, 650, 0},
	} {
		volley := stateNode(0, "STUStatescriptStateWeaponVolley", `, "m_maxNumShots": `+intVar(10)+
			`, "m_numShotsPerSecond": `+floatVar(10)+`, "m_out_SpreadProgress": `+dynamicVar(231)+c.muzzle)
		comp, inst := rigOn(t, nil, []int{0}, volley)
		comp.Now = 0
		inst.State(0).Begin(0)
		w, ok := inst.State(0).H.(*nodes.WeaponVolley)
		if !ok {
			t.Fatalf("%s: state 0 is %T, not a volley", c.name, inst.State(0).H)
		}
		comp.Now = c.at
		got := expr.Float(w.Output(2))
		if math.Abs(got-c.want) > 1e-5 {
			t.Errorf("%s: spread progress at %d ms = %v, want %v", c.name, c.at, got, c.want)
		}
	}
}

// TestAVolleysSpreadProgressCarriesToItsNextActivation: the progress a volley's end leaves in m_out_SpreadProgress (bakes
// the output into it) is the progress its next activation starts from (: the variable held to [0, 1]
// into +0x28C), so the next volley's first shot is already spread, and the recovery takes from it between its shots.
func TestAVolleysSpreadProgressCarriesToItsNextActivation(t *testing.T) {
	t.Parallel()
	volley := stateNode(0, "STUStatescriptStateWeaponVolley", `, "m_maxNumShots": `+intVar(10)+`, "m_numShotsPerSecond": `+
		floatVar(10)+`, "m_out_SpreadProgress": `+dynamicVar(231)+`, "m_projectileLaunch": {"$": "STUStatescriptWeaponVolleyLaunchBasic", `+
		`"m_numShotsUntilMaxSpread": `+floatVar(3)+`, "m_spreadProgressRecoveryBetweenShots": `+floatVar(0.3)+`}`)
	comp, inst := rigOn(t, nil, []int{0}, volley)
	comp.Now = 0
	inst.State(0).Begin(0)
	comp.Now = 150
	inst.State(0).End(false)
	left := float32(2)/3 - float32(0.5)*0.3
	comp.Now = 1000
	inst.State(0).Begin(0)
	w := inst.State(0).H.(*nodes.WeaponVolley)
	if got := w.SpreadAtStart(); math.Abs(got-float64(left)) > 1e-6 {
		t.Fatalf("the second activation starts at %v, want the %v the first left", got, left)
	}
	comp.Now = 1050
	if got, want := expr.Float(w.Output(2)), float64(min(1, float32(1)/3+left)-float32(0.5)*0.3); math.Abs(got-want) > 1e-6 {
		t.Errorf("its first shot's progress is %v, want %v", got, want)
	}
}
