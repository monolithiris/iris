// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package aimstat

import "math"

// A mouse turns the view in whole counts, so every turn from one frame to the next is a multiple of one step: 0.0066 degrees times
// the player's sensitivity (INFERRED from the steps measured: 6.01, 4.81 and 3.00 units of 65536 to a turn are sensitivity 5, 4 and
// 2.5). A program that writes the view itself leaves those steps; one that moves the mouse does not. So does a controller, and a step
// under about 2 units is lost in the frame's rounding: a low share alone says nothing about cheating (Book). A scope turns the view by
// its own, smaller step (0.3 of the other by default), so the turns made through one are not counted (Frame.Scoped).

const (
	turnMost                    = 80 // the widest turn counted, units: a wide turn's place between two steps hangs on the step's last digits
	stepLeast, stepMost         = 1.9, 24.0
	stepTries                   = 900
	roundingLoss        float64 = math.Pi * math.Pi / 3 // whole units round a turn by a triangle of variance 1/6: exp(-2 pi^2 / 6 / step^2)
)

// turns counts a player's small yaw turns by their width.
type turns struct {
	seen [turnMost + 1]int
	n    int
}

func (t *turns) add(d int) {
	if d < 0 {
		d = -d
	}
	if d == 0 || d > turnMost {
		return
	}
	t.seen[d]++
	t.n++
}

// steps is the step the turns fit best, in units, and the share of them in whole steps, from 0 to 1.
func (t *turns) steps() (step, share float64) {
	if t.n == 0 {
		return 0, 0
	}
	best := 0.0
	for i := range stepTries {
		q := stepLeast * math.Pow(stepMost/stepLeast, float64(i)/(stepTries-1))
		c := math.Cos(2 * math.Pi / q)
		before, now, sum := 1.0, c, 0.0 // cos(2 pi d / q) for d = 0, 1, ...
		for d := 1; d <= turnMost; d++ {
			sum += float64(t.seen[d]) * now
			before, now = now, 2*c*now-before
		}
		if fit := sum / float64(t.n); fit > best {
			best, step = fit, q
		}
	}
	if step == 0 {
		return 0, 0
	}
	return step, math.Min(1, best/math.Exp(-roundingLoss/step/step))
}
