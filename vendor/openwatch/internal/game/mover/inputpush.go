// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import "math"

// InputPush is what the statescript's Push states (STUStatescriptStateThrottleInDirection) ask of the body's controls for one frame (CODE: the update
// writes it with into the movement component's ring +0x14B0 at the next frame, 32 bytes an entry: the
// vector +0x00, the frame +0x10, the keep byte +0x14). Vec is the world push, at most length 1; Keep says the player's own
// throttles are added to it (the byte of the last Push walked whose m_addToExistingThrottle is true).
type InputPush struct {
	Frame int
	Vec   [3]float64
	Keep  bool
}

// SetInputPush hangs the push for its frame (one entry: the ring holds 60 for a predicted body, 1 else, and a frame reads
// only the entry stamped with it).
func (m *Mover) SetInputPush(p InputPush) { m.inputPush, m.hasInputPush = p, true }

// pushedThrottles rewrites the command's throttles (right, forward: -1..1) for a frame a push is stamped with, as
// and do before the move reads them: the push turned into the body's frame (angle facing - push, both atan2(x, z),
// the body's facing (sin yaw, 0, cos yaw)), sized by the push's length, plus, with Keep, the own throttles held to length 1.
func (m *Mover) pushedThrottles(right, forward float64, frame int) (float64, float64) {
	if !m.hasInputPush || m.inputPush.Frame != frame {
		return right, forward
	}
	p := m.inputPush
	angle := float64(m.Yaw) * turn
	fx, fz := f32(math.Sin(angle)), f32(math.Cos(angle))
	px, pz := p.Vec[0], p.Vec[2]
	size := f32(math.Sqrt(f32(f32(p.Vec[0]*p.Vec[0]) + f32(p.Vec[1]*p.Vec[1]) + f32(p.Vec[2]*p.Vec[2]))))
	heading := f32(atan2f(fx, fz) - atan2f(px, pz))
	r, f := f32(f32(math.Sin(heading))*size), f32(f32(math.Cos(heading))*size)
	if p.Keep {
		own := f32(f32(right*right) + f32(forward*forward))
		if own > 1.1754944e-38 {
			if n := f32(math.Sqrt(own)); n > 1 {
				right, forward = f32(right/n), f32(forward/n)
			}
		}
		r, f = f32(r+right), f32(f+forward)
	}
	return max(-1, min(1, r)), max(-1, min(1, f))
}

// PushSum is the update 's sum over the Push states on, walked newest first: each gives strength (held to 0..1,
// unset 0) times its direction (normalised; a zero one is (0, 0, 1)); one whose keep flag is true adds to the
// sum and sets keep, one whose flag is false or unset replaces the sum and clears keep. The sum is held to length 1.
func PushSum(dirs [][3]float64, strengths []float64, keeps []bool) ([3]float64, bool) {
	var sum [3]float64
	keep := false
	for i, d := range dirs {
		n2 := f32(f32(d[0]*d[0]) + f32(d[1]*d[1]) + f32(d[2]*d[2]))
		if n2 > 1.1754944e-38 {
			n := f32(math.Sqrt(n2))
			d = [3]float64{f32(d[0] / n), f32(d[1] / n), f32(d[2] / n)}
		} else {
			d = [3]float64{0, 0, 1}
		}
		s := max(0, min(1, strengths[i]))
		v := [3]float64{f32(s * d[0]), f32(s * d[1]), f32(s * d[2])}
		if keeps[i] {
			sum, keep = [3]float64{f32(sum[0] + v[0]), f32(sum[1] + v[1]), f32(sum[2] + v[2])}, true
		} else {
			sum, keep = v, false
		}
	}
	if n2 := f32(f32(sum[0]*sum[0]) + f32(sum[1]*sum[1]) + f32(sum[2]*sum[2])); n2 > 1.1754944e-38 {
		if n := f32(math.Sqrt(n2)); n > 1 {
			sum = [3]float64{f32(sum[0] / n), f32(sum[1] / n), f32(sum[2] / n)}
		}
	}
	return sum, keep
}
