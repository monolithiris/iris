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

// pad is beltWorld's carrying top (entity 77) from x = edge on: the floor alone lies before it.
type pad struct{ edge float64 }

func (p pad) Ray(origin, direction [3]float64, length float64, category int) (float64, collision.TriInfo, bool) {
	if origin[0] < p.edge {
		return 0, collision.TriInfo{}, false
	}
	return belt{}.Ray(origin, direction, length, category)
}

// A body that walks onto a carrier takes it as its parent in the step after the one whose move brought it there, and gives it up the
// same way: the client's step hands the change of parent the record of its one probe,
// made where the body stands at the step's start, before the move. A server that probed again after the move
// parented a tick early: on Lijiang's spawn door (stock replay s35, frames 4622-4673) every landing beside the leaf linked it while the
// client stayed on the door step.
func TestABodyTakesTheParentOfTheGroundItsStepStartedOn(t *testing.T) {
	t.Parallel()
	const s, edge = 40.0, 2.0
	world := collision.NewWorld([]collision.Triangle9{{-s, 0, -s, -s, 0, s, s, 0, s}, {-s, 0, -s, s, 0, s, s, 0, -s}}, nil, nil, "pad", nil).WithOverlay(pad{edge: edge})
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{0, 0.5, 0}, 16384, world, DefaultData(), collision.Mover) // facing +x
	m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
		return [3]float64{}, props.Quat{0, 0, 0, 1}, entity == 77
	})
	frame := 0
	step := func(forward int) {
		frame++
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Forward: forward, Yaw: 16384, Subframe: commands.NoSubframe}, 0.016, frame)
	}
	for i := 0; i < 40; i++ { // settle on the floor
		step(0)
	}
	if m.Parent() != 0 {
		t.Fatalf("the body on the floor has parent %d, want none", m.Parent())
	}
	onto := 0
	for i := 0; i < 120 && onto == 0; i++ {
		step(127)
		if m.Position[0] >= edge {
			onto = frame
		}
	}
	if onto == 0 {
		t.Fatalf("the body did not walk onto the pad: at %v", m.Position)
	}
	if m.Parent() != 0 {
		t.Fatalf("frame %d: the move brought the body onto the pad (x %.3f) and it has parent %d in that step, want none (the step's probe was made at its start, off the pad)", onto, m.Position[0], m.Parent())
	}
	step(127)
	if m.Parent() != 77 {
		t.Fatalf("frame %d: the body on the pad has parent %d in the step after, want the pad (77)", frame, m.Parent())
	}
}
