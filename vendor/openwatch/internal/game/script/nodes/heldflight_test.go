// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// flightWorld is a world whose mover flies the held flights: it keeps the one it is given and answers the status set on it; its
// capsule's offset is a common body's off a wall (radius 0.5, height 2) and its cast ends where it is aimed.
type flightWorld struct {
	runtime.BaseWorld
	flight *nodes.HeldFlight
	status int
}

func (w *flightWorld) HoldFlight(_ [3]int, f *nodes.HeldFlight) { w.flight = f }
func (w *flightWorld) FlightStatus([3]int) int                  { return w.status }
func (w *flightWorld) FliesHeld() bool                          { return true }
func (w *flightWorld) CapsuleOffset(n expr.Vec3) (expr.Vec3, bool) {
	return expr.Vec3{X: 0.5 * n.X, Y: -(0.5 - 0.5*n.Y) * 2, Z: 0.5 * n.Z}, true
}
func (w *flightWorld) CastCapsuleTo(_, to expr.Vec3) (expr.Vec3, bool) { return to, true }

// A MoveTo without m_robustDstResolve is flown by the mover too, to the point as the
// node gives it: no capsule offset and no cast, and no refusal however near the point is.
func TestAMoveToWithoutTheCastFlagFliesToItsPoint(t *testing.T) {
	t.Parallel()
	vec := func(x, y, z float64) string {
		return fmt.Sprintf(`{"$": "STUConfigVarVec3", "m_value": {"$": "teVec3", "X": %v, "Y": %v, "Z": %v}}`, x, y, z)
	}
	w := &flightWorld{}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, "STUStatescriptStateMoveTo", `, "m_destinationPos": `+vec(-0.5, 0, 0)+
		`, "m_destinationNorm": `+vec(-1, 0, 0)+`, "m_speed": `+floatVar(17)))
	inst.State(0).Begin(0)
	if w.flight == nil {
		t.Fatal("the MoveTo without the flag gave the mover no flight")
	}
	if got := w.flight.Destination; got != (expr.Vec3{X: -0.5, Y: 0, Z: 0}) {
		t.Fatalf("the flight's destination %v, want the node's point (-0.5, 0, 0)", got)
	}
	if !inst.State(0).Active || w.flight.Speed != 17 {
		t.Fatalf("the MoveTo is on: %v, its flight's speed %v: want on and 17", inst.State(0).Active, w.flight.Speed)
	}
}

// A MoveTo with m_robustDstResolve gives the mover its flight to the point moved off the surface by the capsule, with
// the client's defaults for the fields its node leaves out, and finishes on the frame the mover's flight arrives.
func TestAHeldMoveToFliesToTheCastDestinationAndEndsOnArrival(t *testing.T) {
	t.Parallel()
	vec := func(x, y, z float64) string {
		return fmt.Sprintf(`{"$": "STUConfigVarVec3", "m_value": {"$": "teVec3", "X": %v, "Y": %v, "Z": %v}}`, x, y, z)
	}
	w := &flightWorld{}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, "STUStatescriptStateMoveTo", `, "m_robustDstResolve": `+boolVar(1)+
		`, "m_destinationPos": `+vec(4, 3, 0)+`, "m_destinationNorm": `+vec(-1, 0, 0)+`, "m_speed": `+floatVar(25)+`, "m_accel": `+floatVar(100)))
	inst.State(0).Begin(0)
	if w.flight == nil {
		t.Fatal("the held MoveTo gave the mover no flight")
	}
	if got := w.flight.Destination; got != (expr.Vec3{X: 3.5, Y: 2, Z: 0}) {
		t.Fatalf("the flight's destination %v, want the point moved half the height down and a radius off the wall, (3.5, 2, 0)", got)
	}
	if w.flight.Speed != 25 || w.flight.Accel != 100 || w.flight.CapTotal != 10000 || w.flight.Progress != 0 {
		t.Fatalf("the flight %+v: want m_speed 25, "+stuname.M_accel+" 100, the caps' default 10000 and the progress default 0", *w.flight)
	}
	inst.Comp.RunFrame(1, nil)
	if !inst.State(0).Active {
		t.Fatal("the MoveTo ended before its flight arrived")
	}
	w.status = 4
	inst.Comp.RunFrame(2, nil)
	if inst.State(0).Active {
		t.Fatal("the MoveTo is on after its flight arrived")
	}
	if w.flight != nil {
		t.Fatal("the MoveTo's end left its flight with the mover")
	}
}
