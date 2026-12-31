// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"
)

// Catches (netsmooth round 40, the bench's Assassin: records of 10-14 m/s while she went 0.005-0.1 m a frame, pushed into a
// wall): the velocity the other clients are sent is the step a blocked body made, not the speed it was pushed at; a body that
// runs free is sent its own velocity, and a body that went farther than its velocity (a teleport, whose break tells the clients)
// keeps it too. The merge with main's server rewrite dropped it (live 2026-11-03: desyncs running into objects).
func TestABlockedBodyIsShownTheStepItMade(t *testing.T) {
	const frame = 0.016
	before := [3]float64{0, 1, 0}
	step := func(x float64, velocity [3]float64) *Mover {
		return &Mover{Position: [3]float64{x, 1, 0}, Velocity: velocity,
			history: []Snapshot{{Frame: 10, Position: before}, {Frame: 11, Position: [3]float64{x, 1, 0}}}}
	}
	run := [3]float64{5.5, 0, 0}
	if m := step(5.5*frame, run); m.ShownVelocity(frame) != run {
		t.Fatalf("a free run is shown %v, its velocity is %v", m.ShownVelocity(frame), run)
	}
	pushed := [3]float64{-14, -1.4, -2.3}
	got := step(-0.005, pushed).ShownVelocity(frame)
	if math.Abs(got[0]+0.005/frame) > 1e-3 || math.Abs(got[2]) > 1e-3 || got[1] != -1.4 {
		t.Fatalf("a blocked step of 0.005 m is shown %v, want (-0.31, -1.4, 0)", got)
	}
	if m := step(-5, pushed); m.ShownVelocity(frame) != pushed { // a jump of 5 m: farther than the velocity carries it
		t.Fatalf("a teleport is shown %v, its velocity is %v", m.ShownVelocity(frame), pushed)
	}
}
