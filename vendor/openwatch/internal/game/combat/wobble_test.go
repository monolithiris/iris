// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"
)

// TestABarrageRocketTurnsInItsHelixAsTheStockClientDrawsIt flies a rocket with Pharah's Barrage wobble (01B:2B values) and
// checks its place each tick against the stock closed form: origin + v t + a A(t) sin th + b A(t) cos th,
// th = (t freq + phase) 2 pi, the draws from the client's table at the rocket's random index. Without the wobble the
// rocket flies straight and misses by up to the 1.5 m amplitude.
func TestABarrageRocketTurnsInItsHelixAsTheStockClientDrawsIt(t *testing.T) {
	t.Parallel()
	w := Wobble{Ramp: 0.2, Helix: 1, Flip: 0.5, Phase: [2]float32{0, 1}, Freq: [2]float32{0.1, 1}, Amp: [2]float32{0.2, 1.5},
		Angle: [2]float32{10, 360}}
	for _, n := range []uint16{0, 77, 4093, 16000} {
		v := Vec{3, 0, 34}
		r := &Rocket{Position: Vec{10, 2, -5}, Velocity: v, Left: 5, Random: n, Flight: Flight{Speed: 34.1, Wobble: []Wobble{w}}}
		start := r.Position
		fwd := Vec{v[0] / math.Hypot(v[0], v[2]), 0, v[2] / math.Hypot(v[0], v[2])}
		a := Vec{-fwd[2], 0, fwd[0]} // fwd x up, up = (0,1,0)
		b := Vec{a[1]*fwd[2] - a[2]*fwd[1], a[2]*fwd[0] - a[0]*fwd[2], a[0]*fwd[1] - a[1]*fwd[0]}
		i := uint32(n)
		phase := float64(tableRand(i+4, 0, 1))
		freq := float64(tableRand(i+5, 0.1, 1))
		if tableRand(i+3, 0, 1) <= 0.5 {
			freq = -freq
		}
		amp := float64(tableRand(i+6, 0.2, 1.5))
		worst := 0.0
		for k := 1; k <= 60; k++ {
			r.settle(r.plan())
			tt := float64(k) * Tick
			A := amp * math.Min(1, tt/0.2)
			th := (tt*freq + phase) * 2 * math.Pi
			for j := range 3 {
				want := start[j] + v[j]*tt + a[j]*A*math.Sin(th) + b[j]*A*math.Cos(th)
				worst = max(worst, math.Abs(r.Position[j]-want))
			}
		}
		if worst > 0.001 {
			t.Errorf("index %d: the rocket strays %.1f mm from the stock helix", n, worst*1000)
		}
	}
}
