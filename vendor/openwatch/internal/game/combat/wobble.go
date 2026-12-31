// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Wobble is a volley's wobble motion (STUStatescriptWeaponProjectileMotionWave, an m_projectileMotions entry; Pharah's Barrage has one) as the client
// copies it: the builder evaluates the record's twelve values in order, the STU's +0x8..+0x60
// to the runtime record's floats +0x20..+0x4C, a null value 0 (xmm7, zeroed at the
// builder's start). The table offsets name the fields: +0x8 m_startTime (record +0x20, not read by the motion), +0x10
// m_fadeInDuration Ramp, +0x18 m_spiralProbability Helix, +0x20 m_invertProbability Flip, +0x28/+0x30 m_minPhase/m_maxPhase Phase, +0x38/+0x40
// m_minFrequency/m_maxFrequency Freq, +0x48/+0x50 m_minMagnitude/m_maxMagnitude Amp, +0x58/+0x60 m_minAngleInDegrees/m_maxAngleInDegrees Angle.
type Wobble struct {
	// Ramp is the seconds over which the amplitude grows from 0 to full (record +0x24).
	Ramp float32
	// Helix and Flip are the chances (0..1) that a projectile turns in a helix (else it swings in one plane) and that it
	// turns the other way (record +0x28, +0x2C).
	Helix, Flip float32
	// Phase (revolutions), Freq (revolutions a second), Amp (metres) and Angle (degrees, the swing's plane about the
	// flight) are the ranges each projectile draws its own from (record +0x30..+0x4C).
	Phase, Freq, Amp, Angle [2]float32
}

// wobbleOf reads one STUStatescriptWeaponProjectileMotionWave motion.
func wobbleOf(state *runtime.State, m data.Object) Wobble {
	v := func(name string) float32 { return float32(valueOf(state, m[name], 0)) }
	return Wobble{
		Ramp: v(stuname.M_fadeInDuration), Helix: v(stuname.M_spiralProbability), Flip: v(stuname.M_invertProbability),
		Phase: [2]float32{v(stuname.M_minPhase), v(stuname.M_maxPhase)}, Freq: [2]float32{v(stuname.M_minFrequency), v(stuname.M_maxFrequency)},
		Amp: [2]float32{v(stuname.M_minMagnitude), v(stuname.M_maxMagnitude)}, Angle: [2]float32{v(stuname.M_minAngleInDegrees), v(stuname.M_maxAngleInDegrees)},
	}
}

// The wobble's turn of 2 pi and degree, as the client's floats.
const (
	wobbleTurn   float32 = 6.2831855
	wobbleDegree float32 = 0.017453292
)

// wobbleDraw is one projectile's draw of a wobble: the client's draws them each tick from the table at the
// projectile's random index n (projectile +0x74, the spawner's clientRandomIndex(seed, shot, place), copied
// from the spawn parameters' +0x60): helix = draw(n+2, 0, 1) <= Helix, flip = draw(n+3, 0, 1) <= Flip,
// phase = draw(n+4, Phase), freq = draw(n+5, Freq), amp = draw(n+6, Amp).
type wobbleDraw struct {
	helix            bool
	phase, freq, amp float32
	angle            float32
}

func (w Wobble) draw(n uint16) wobbleDraw {
	i := uint32(n)
	d := wobbleDraw{helix: tableRand(i+2, 0, 1) <= w.Helix}
	flip := tableRand(i+3, 0, 1) <= w.Flip
	d.phase = tableRand(i+4, w.Phase[0], w.Phase[1])
	d.freq = tableRand(i+5, w.Freq[0], w.Freq[1])
	d.amp = tableRand(i+6, w.Amp[0], w.Amp[1])
	if flip {
		d.freq = -d.freq
	}
	if !d.helix { // the plane's angle, drawn only for a swing
		d.angle = tableRand(i+5, w.Angle[0], w.Angle[1])
	}
	return d
}

// offset is the wobble's sideways offset at t seconds of flight: none at t <= 0; the amplitude
// grows linearly over Ramp; a helix turns th = (t*freq + phase) * 2 pi, a swing scales the amplitude by
// sin(t*freq*2 pi + phase*2 pi) along the fixed angle; the offset is (A*sin th, A*cos th).
func (w Wobble) offset(d wobbleDraw, t float32) (float32, float32) {
	if !(t > 0) {
		return 0, 0
	}
	a := d.amp
	if !(t > w.Ramp) {
		a = float32(a * float32(t/w.Ramp))
	}
	var th float32
	if d.helix {
		th = float32(float32(float32(t*d.freq)+d.phase) * wobbleTurn)
	} else {
		x := float32(float32(float32(t*d.freq)*wobbleTurn) + float32(d.phase*wobbleTurn))
		a = float32(a * sinf(x))
		th = float32(d.angle * wobbleDegree)
	}
	return float32(a * sinf(th)), float32(a * cosf(th))
}

// shift is how far a wobble moves a projectile of random index n flying with velocity v from age t to t+dt (the client's
// , only while the projectile has not bounced, projectile +0x128 == 0): along a = |fwd x up| ((1,0,0) when that
// has no length) by the change of the first offset, and along b = a x fwd by the change of the second, fwd being the
// velocity's direction ((0,0,1) when it has none) and up (0,1,0).
func (w Wobble) shift(n uint16, v Vec, t, dt float32) vec32 {
	d := w.draw(n)
	fwd, ok := norm32(vec32{float32(v[0]), float32(v[1]), float32(v[2])})
	if !ok {
		fwd = vec32{0, 0, 1}
	}
	a, ok := norm32(cross32(fwd, vec32{0, 1, 0}))
	if !ok {
		a = vec32{1, 0, 0}
	}
	b := cross32(a, fwd)
	p1, p2 := w.offset(d, t)
	q1, q2 := w.offset(d, float32(t+dt))
	d1, d2 := float32(q1-p1), float32(q2-p2)
	var out vec32
	for i := range out {
		out[i] = float32(float32(a[i]*d1) + float32(b[i]*d2))
	}
	return out
}
