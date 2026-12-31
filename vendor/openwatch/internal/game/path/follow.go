// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package path

import "math"

// Follower modes (STUUnsynchronizedSplineMover m_mode): the client's four path functions.
const (
	ModeLaps     = 0 // runs the route again and again, counting the laps
	ModeOnce     = 1 // stops at the end
	ModeLoop     = 2 // runs the route again and again
	ModePingPong = 3 // goes to the end and back
)

// Follow is the pose of a path follower at a time: the client's per-tick pose of a moving platform, as reads the
// client. speed is in m/s, pause the seconds it stands at the route's end before it starts again, offset the fraction of the route
// it starts at. tangent is the unit direction of travel (zero while it holds); distance the way along the route.
//
// The time counts from the server's start, not the match's, and the function works in float32 from its first line (the same
// notes: the time is made a float32, then multiplied by the speed): after a day at 4 m/s the distance has steps of 3 cm, after a
// week the time itself has steps of four ticks. Those steps are the client's own, and a body that rides a follower is kept in
// its frame, so the arithmetic stays as it is at any time; only the laps are not taken off one at a time (wrap).
func (r *Route) Follow(time float64, speed float32, mode int, pause, offset float32) (pos, tangent Vec, distance float32) {
	length := r.total
	if len(r.segments) == 0 || length <= 0 {
		return Vec{}, Vec{}, 0
	}
	d := float32(time) * speed
	holding := false
	if pause > 0 {
		hold := speed * pause
		cycle := length + hold
		q := d / cycle
		n := float32(math.Floor(float64(q)))
		rem := d - float32(math.Trunc(float64(q)))*cycle
		if rem >= hold {
			d = (n*length + rem) - hold
		} else {
			d, holding = n*length, true
		}
	}
	d += length * offset
	laps := 0
	switch mode {
	case ModeOnce:
		d = min(d, length)
	default:
		d, laps = wrap(d, length)
	}
	backwards := mode == ModePingPong && laps%2 == 1
	if backwards {
		d = length - d
	}
	pos, tangent, _ = r.Pose(max(d, 0))
	if backwards {
		for i := range tangent {
			tangent[i] = -tangent[i]
		}
	}
	if holding {
		tangent = Vec{}
	}
	return pos, tangent, d
}

// past reports whether the client's loop takes another lap off a distance: it is past the route's end, or within 4 mm of it.
func past(d, length float32) bool { return math.Abs(float64(d-length)) <= 0.004 || d > length }

// fraction is the bits of a float32 below its exponent: how many of its steps it stands above the power of two under it.
const fraction = 1<<23 - 1

// wrap takes the whole laps off a distance and counts them, with the result of the client's loop: `while past(d): d = d - length`
// in float32, one subtraction a lap. The maps' followers run up to 24,000 laps a day, and the distance counts from the server's
// start, so the loop as written costs every pose of every follower more with each day the server is up (a tick of Oasis with
// one player: 0.34 ms on a fresh server, 2.9 ms after a week, 12 ms after thirty days).
//
// The loop's result is not the remainder of a division. Each subtraction rounds to the float's step at the distance, which is
// wider than the length's own after a lap or two, so a lap takes off a little more or less than the length, the same way
// again and again: over the followers of Oasis a remainder of the exact distance is up to 0.9 m from the loop's within the
// server's first hour and 19 m within four. So the laps are still the loop's, taken many at once where they are all alike.
// While the distance stays between two powers of two it is a whole number of the float's steps u there; with the length
// q u + f (0 <= f < u), the rounded d - length is d - q u when f < u / 2 and d - (q + 1) u when f > u / 2, whatever d is. When f
// is exactly u / 2 the tie goes to the even number of steps, and since the result of a lap is then always even, every lap after
// the first takes off the same there too. So two laps taken for real between the same two powers of two show what every lap
// after them takes off there, and those are taken at once, in whole steps. The last of them is left to the loop: its exact
// difference may lie under the power of two, where the steps are half as wide.
func wrap(d, length float32) (float32, int) {
	laps := 0
	for past(d, length) {
		once := d - length
		if once == d {
			// The float's step here is more than two laps (1035 days up for the first of the maps' followers to get there): a
			// lap no longer moves the distance and the client's loop never ends. No pose is the client's then; this one is on
			// the route, and the server stays up.
			rest := math.Mod(float64(d), float64(length))
			return float32(rest), laps + int((float64(d)-rest)/float64(length))
		}
		laps++
		if !past(once, length) {
			return once, laps
		}
		d = once - length
		laps++
		a, b := math.Float32bits(once), math.Float32bits(d)
		if a>>23 != b>>23 || math.Float32frombits(a&^fraction) <= length {
			continue // not between the same two powers of two, or so near the end that a lap may be the last
		}
		if step := int(a&fraction) - int(b&fraction); step > 0 {
			n := (int(b&fraction) - 1) / step // the laps that leave the distance a step above the power of two
			d = math.Float32frombits(b - uint32(n*step))
			laps += n
		}
	}
	return d, laps
}
