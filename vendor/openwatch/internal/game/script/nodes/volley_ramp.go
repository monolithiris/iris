// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

// volleyRamp is a volley's fire-rate ramp: m_fireRateMod (STUStatescriptWeaponVolleyFireRateMod) on STUStatescriptStateWeaponVolley (+0x1B8). The builder
// makes its record: +0x20 m_finalNumShotsPerSecond (final rate), +0x24 m_numShotsPerSecondChangePerSecond (acceleration), +0x28
// m_secondsToReachFinalNumShotsPerSecond (ramp time), each evaluated with default 0, and puts it at the volley data's +0x38. The begin
// fills the volley from it: +0x298 final rate rf = +0x20 (no ramp: the start rate +0x290 r0); acceleration +0x294 a =
// |+0x24| toward rf when +0x24 > 0 (0 when rf = r0), else (rf - r0) / max(+0x28, 1e-5); ramp time +0x29C T = (rf - r0) / a (0
// when a = 0); shots during the ramp +0x2A0 N = ((a * 0.5) * T + r0) * T; all float32.
// CENSUS (s136): no 1.74 volley sets m_fireRateMod (fields.tsv of every 01B asset: 98 volleys, none with it; the collected graph store:
// 107 volleys, none) and STUStatescriptWeaponVolleyFireRateMod has no instance. The path is here so a graph that sets it fires as the client does.
// Like the other volley settings the server evaluates it at the begin; the client at the build (same for a static value).
type volleyRamp struct {
	on              bool
	r0, rf, a, t, n float32
}

// rampOf reads the ramp of a volley starting at rate r0 (float32 of the start rate); a volley without m_fireRateMod has none.
func (w *WeaponVolley) rampOf(r0 float32) volleyRamp {
	rec, _ := w.Field("m_fireRateMod").(data.Object)
	if rec == nil {
		return volleyRamp{r0: r0, rf: r0}
	}
	value := func(name string) float32 {
		if cfg := rec[name]; cfg != nil {
			return float32(expr.Float(w.Evaluate(cfg, false)))
		}
		return 0
	}
	return makeRamp(r0, value("m_finalNumShotsPerSecond"), value("m_numShotsPerSecondChangePerSecond"), value("m_secondsToReachFinalNumShotsPerSecond"))
}

// makeRamp is the begin's ramp fill from the start rate, the final rate, the acceleration and the ramp time.
func makeRamp(r0, rf, accel, rampTime float32) volleyRamp {
	r := volleyRamp{r0: r0, rf: rf}
	switch {
	case accel <= 0:
		r.a = float32(rf-r0) / max(rampTime, 1e-5)
	case r0 < rf:
		r.a = float32(math.Abs(float64(accel)))
	case rf < r0:
		r.a = -float32(math.Abs(float64(accel)))
	}
	if r.a != 0 {
		r.t = float32(rf-r0) / r.a
	}
	r.n = float32(float32(float32(r.a*0.5)*r.t)+r0) * r.t
	r.on = r.a != 0
	return r
}

// shotTime is: the ms after the start at which shot k leaves. No ramp (or k < 0): R(k / r0 * 1000). During the ramp (k
// < N): R((sqrt(2a * k + r0 * r0) - r0) / a * 1000); after it: R(((k - N) / rf + T) * 1000); R rounds half away from zero, in
// float32.
func (r volleyRamp) shotTime(k int, rate float64) int {
	kf := float32(k)
	if !r.on || kf < 0 {
		return shotTime(k, rate)
	}
	if kf < r.n {
		s := clientSqrt(float32(float32(r.a+r.a)*kf) + float32(r.r0*r.r0))
		v := float32(float32(s-r.r0)/r.a) * 1000
		if v < 0 {
			return int(cvtt32(float32(v - 0.5)))
		}
		return int(cvtt32(float32(v + 0.5)))
	}
	return expr.RoundHalfAway(float64(float32(float32(float32(kf-r.n)/r.rf)+r.t) * 1000))
}

// shotsAt is with a ramp: e = elapsed * 0.001; before T the shots are ((a * 0.5) * e + r0) * e, after it ((a * 0.5) * T
// + r0) * T + (e - T) * rf; floored (-1 before the start).
func (r volleyRamp) shotsAt(elapsed int) int {
	e := float32(float32(elapsed) * float32(ms()))
	if e < 0 {
		return -1
	}
	h := float32(r.a * 0.5)
	var s float32
	if r.t <= e {
		s = float32(float32(float32(h*r.t)+r.r0)*r.t) + float32(float32(e-r.t)*r.rf)
	} else {
		s = float32(float32(h*e)+r.r0) * e
	}
	return int(math.Floor(float64(s)))
}

// rateAt is the rate output elapsed ms after the start: a * e + r0 during the ramp,
// rf after it.
func (r volleyRamp) rateAt(elapsed int) float64 {
	e := float32(float32(elapsed) * float32(ms()))
	if e < 0 {
		return float64(r.r0)
	}
	if r.t <= e {
		return float64(r.rf)
	}
	return float64(float32(r.a*e) + r.r0)
}

// clientSqrt is the client's square root: 0 at or below 1.1754944e-36, else one Newton step from the
// reciprocal-root estimate: x * ((3 - x * y * y) * (y * 0.5)). CODE: the estimate y is
// approximation that differs between CPUs; this takes the correctly rounded 1/sqrt(x), so a result can differ in the last bits,
// which moves a shot by 1 ms only when the time lands within a few ulp of a half ms.
func clientSqrt(x float32) float32 {
	if !(x > math.Float32frombits(0x03C80000)) {
		return 0
	}
	y := float32(1 / math.Sqrt(float64(x)))
	yy := float32(y * y)
	half := float32(y * 0.5)
	u := float32(3 - float32(x*yy))
	return float32(x * float32(u*half))
}

// cvtt32 truncates toward zero as.
func cvtt32(v float32) int32 {
	return int32(v)
}
