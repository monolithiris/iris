// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
)

// Class 5: the move puts the body at
// the point every tick it is on, whatever lies between; with m_updateVel the velocity becomes the step's displacement over
// the step, held to 100 m/s; off, the body moves as before.
func TestTheSetPositionModifierPutsTheBodyAtItsPoint(t *testing.T) {
	t.Parallel()
	m := testMover()
	at := [3]float64{3, 1, 2}
	m.StartSetPosition(SetPositionFields{At: at, UpdateVel: true})
	m.Step(commands.Command{Frame: 1, Subframe: commands.NoSubframe}, 0.016, 1)
	body := wide(m.engineBody().Position())
	for k := range at {
		if math.Abs(body[k]-at[k]) > 1e-4 { // the state's quantise after the move
			t.Fatalf("the body is at %v after a tick, want the point %v (to the state's grid)", body, at)
		}
	}
	if !m.SetPosition() {
		t.Fatal("class 5 came off by itself")
	}
	speed := math.Sqrt(m.Velocity[0]*m.Velocity[0] + m.Velocity[1]*m.Velocity[1] + m.Velocity[2]*m.Velocity[2])
	if speed > setPositionFast+1e-3 || speed < 50 {
		t.Fatalf("the velocity is %v (%.2f m/s), want the step's displacement over the step held to 100 m/s", m.Velocity, speed)
	}
	m.EndSetPosition()
	if m.SetPosition() {
		t.Fatal("class 5 is still on after its end")
	}
}
