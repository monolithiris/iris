// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// TestAVolleysShotsFollowItsFireRateRamp: a volley with a fire-rate ramp (m_fireRateMod, STUStatescriptWeaponVolleyFireRateMod) fires shot k at the
// client's time: during the ramp R((sqrt(2a k + r0^2) - r0) / a * 1000), after it R(((k - N) / rf + T) * 1000), with
// the begin 's a, T = (rf - r0) / a and N = (a / 2 T + r0) T. Start rate 5, final rate 20, acceleration 40 (or a ramp time
// of 0.375 s, which gives the same a): T = 0.375 s, N = 4.6875 shots. No 1.74 volley sets the ramp (census: 98 volleys, none), so
// the volley is made here. A volley without a ramp at Echo's rate 15 (0x1C36 n1) keeps R(k / 15 * 1000). Fails while the server
// has no ramp (the ramped volley then fires at 5 a second: 0, 200, 400 ...).
func TestAVolleysShotsFollowItsFireRateRamp(t *testing.T) {
	t.Parallel()
	ramped := []int{0, 131, 215, 282, 339, 391, 441, 491}
	for _, c := range []struct {
		name  string
		rate  float64
		extra string
		want  []int
		rates map[int]float64 // the rate output (slot 1) at ms
	}{
		{"ramp by acceleration", 5, `, "m_fireRateMod": {"$": "STUStatescriptWeaponVolleyFireRateMod", "m_finalNumShotsPerSecond": ` + floatVar(20) + `, "m_numShotsPerSecondChangePerSecond": ` +
			floatVar(40) + `}`, ramped, map[int]float64{100: 9, 250: 15, 375: 20, 600: 20}},
		{"ramp by ramp time", 5, `, "m_fireRateMod": {"$": "STUStatescriptWeaponVolleyFireRateMod", "m_finalNumShotsPerSecond": ` + floatVar(20) + `, "m_secondsToReachFinalNumShotsPerSecond": ` +
			floatVar(0.375) + `}`, ramped, map[int]float64{100: 9, 600: 20}},
		{"Echo 0x1C36 rate 15, no ramp", 15, ``, []int{0, 67, 133, 200, 267, 333, 400, 467}, map[int]float64{100: 15, 600: 15}},
	} {
		volley := stateNode(0, "STUStatescriptStateWeaponVolley", `, "m_maxNumShots": `+intVar(len(c.want))+
			`, "m_numShotsPerSecond": `+floatVar(c.rate)+c.extra)
		comp, inst := rigOn(t, nil, []int{0}, volley)
		comp.Now = 0
		inst.State(0).Begin(0)
		w, ok := inst.State(0).H.(*nodes.WeaponVolley)
		if !ok {
			t.Fatalf("%s: state 0 is %T, not a volley", c.name, inst.State(0).H)
		}
		w.Report(1000)
		if len(comp.Shots) != len(c.want) {
			t.Fatalf("%s: %d shots, want %d", c.name, len(comp.Shots), len(c.want))
		}
		for k, s := range comp.Shots {
			if s.Time != c.want[k] {
				t.Errorf("%s: shot %d at %d ms, want %d", c.name, k, s.Time, c.want[k])
			}
		}
		for at, want := range c.rates {
			comp.Now = at
			if got := expr.Float(w.Output(1)); got != want {
				t.Errorf("%s: rate output at %d ms = %v, want %v", c.name, at, got, want)
			}
		}
	}
}
