// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/roles"
)

// A tick whose ground phase a modifier takes keeps the link that phase left: the client's step
// jumps from its modifier loop to, past the probe, the carry record, the change of parent and the
// ground phase, and probes no more after the move. A flying body over a carrier does not board it.
func TestAFlyingBodyOverACarrierDoesNotTakeItAsParent(t *testing.T) {
	t.Parallel()
	const s, edge = 40.0, 2.0
	world := collision.NewWorld([]collision.Triangle9{{-s, 0, -s, -s, 0, s, s, 0, s}, {-s, 0, -s, s, 0, s, s, 0, -s}}, nil, nil, "pad", nil).WithOverlay(pad{edge: edge})
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{edge + 1, 0.5, 0}, 16384, world, DefaultData(), collision.Mover)
	m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
		return [3]float64{}, props.Quat{0, 0, 0, 1}, entity == 77
	})
	frame := 0
	step := func() {
		frame++
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Yaw: 16384, Subframe: commands.NoSubframe}, 0.016, frame)
	}
	for i := 0; i < 40; i++ { // settle on the pad
		step()
	}
	if m.Parent() != 77 {
		t.Fatalf("the body standing on the pad has parent %d, want the pad (77)", m.Parent())
	}
	m.StartFlight(0)
	for i := 0; i < 10; i++ {
		step()
		if m.Parent() != 0 {
			t.Fatalf("flight tick %d at %v: parent %d, want none (the flight's ground phase leaves the frame and the step makes no change of parent)", i+1, m.Position, m.Parent())
		}
	}
}
