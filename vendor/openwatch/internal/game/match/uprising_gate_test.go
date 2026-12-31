// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/script/runtime"
)

// This is an isolated original-message/collision test, not a mission route.
func TestUprisingAuthoredGateAnimationOpensCollision(t *testing.T) {
	a, _ := uprisingBench(t, true)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	if a.m.stage() != 2 {
		t.Fatal("original selection did not enter play")
	}
	var gate *solid
	for i := range a.m.solids {
		s := &a.m.solids[i]
		if s.runner != nil && s.runner.Comp.Running(0xD58) != nil {
			gate = s
			break
		}
	}
	if gate == nil || gate.slide == nil {
		t.Fatal("original gate/collision graph unavailable")
	}
	origin, end := [3]float64{-100.4, 1.55, -4.7}, [3]float64{-116.125, 1.55, -1.625}
	dx, dz := end[0]-origin[0], end[2]-origin[2]
	distance := math.Hypot(dx, dz)
	direction := [3]float64{dx / distance, 0, dz / distance}
	_, closedFace, closed := gate.body.Ray(origin, direction, distance, collision.Team0)
	if !closed {
		t.Fatal("the closed gate does not meet the approach ray")
	}
	if n := gate.runner.Comp.SendMessage(0x0240000000000715, &runtime.Params{}, a.m.mode.Comp.Entity); n == 0 {
		t.Fatal("original gate did not accept its opening message")
	}
	a.run(8)
	a.m.refresh(gate, 0)
	// The original clip swaps the intact gate (node13) and its rubble
	// (node54); rubble may still meet the approach ray. Check the part that
	// blocked the closed passage, rather than assuming an empty doorway.
	closedPart := gate.body
	closedPart.Shapes = nil
	for _, shape := range gate.shapes {
		if int(shape.Node) == closedFace.Part {
			closedPart.Shapes = append(closedPart.Shapes, shape)
		}
	}
	if len(closedPart.Shapes) == 0 {
		t.Fatal("the gate lost its original collision part instead of posing it")
	}
	if _, _, hit := closedPart.Ray(origin, direction, distance, collision.Team0); hit {
		t.Fatalf("intact gate part%d still blocks after the original opening clip", closedFace.Part)
	}
}
