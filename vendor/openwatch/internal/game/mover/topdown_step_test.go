// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/roles"
)

// Doomfist's Meteor Strike holds the body at the node's height (+0x1C, m_maxColumnHeight) above the floor while it moves: the class-13
// step casts the floor and the ceiling, tries its levels from the top down (no +0x18) and the move places the body at
// the best level's end instead of sweeping it, so gravity's speed never brings it down. Before the step was run the
// server swept the body and it fell to the floor (feet 0) while the client's stayed up. Control: the same body without the
// class lands. The hover's height follows from the step: the ceiling is the middle + 4 - 0 (P.y - floor), the top level
// floor((span - H)/R) R above the floor.
func TestTopDownStepHoldsTheBodyAboveTheFloor(t *testing.T) {
	t.Parallel()
	world := boxWorld([3]float64{20, 0, 20}, [3]float64{21, 1, 21}) // a floor; the box is far off the path
	run := func(topDown bool) *Mover {
		ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
		m := ms.New([3]float64{0, 0, 0}, 0, world, DefaultData(), 0x8)
		for f := 1; f <= 10; f++ {
			m.Step(commands.Command{Frame: uint32(f), Follows: uint32(f - 1), Subframe: commands.NoSubframe}, 1.0/60, f)
		}
		if topDown {
			m.StartTopDown(TopDownFields{Height: 4, Floor: TopDownNoFloor})
		}
		for f := 11; f <= 70; f++ {
			m.Step(commands.Command{Frame: uint32(f), Follows: uint32(f - 1), Forward: 127, Subframe: commands.NoSubframe}, 1.0/60, f)
		}
		return m
	}
	m := run(true)
	if m.Position[1] < 2 {
		t.Fatalf("top-down feet at %.3f after 1 s, want held above 2 m (the step's top level)", m.Position[1])
	}
	if m.Position[2] < 0.5 {
		t.Fatalf("top-down body at z %.3f, want it moved forward by the level move", m.Position[2])
	}
	if c := run(false); c.Position[1] > 0.05 {
		t.Fatalf("control: feet at %.3f, want on the floor", c.Position[1])
	}
}

// With +0x18 (m_useLowestResultInsteadOfHighest) the levels run up from the floor and the final cast drops the body onto it: the body stays on the
// floor (from the best raised by R down to max(T.y - (+0x1C + 1), +0x20), its stop less the radius lowering it).
func TestTopDownStepBelowDropsOntoTheFloor(t *testing.T) {
	t.Parallel()
	world := boxWorld([3]float64{20, 0, 20}, [3]float64{21, 1, 21})
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{0, 0, 0}, 0, world, DefaultData(), 0x8)
	for f := 1; f <= 10; f++ {
		m.Step(commands.Command{Frame: uint32(f), Follows: uint32(f - 1), Subframe: commands.NoSubframe}, 1.0/60, f)
	}
	m.StartTopDown(TopDownFields{Below: true, Height: 4, Floor: TopDownNoFloor})
	for f := 11; f <= 70; f++ {
		m.Step(commands.Command{Frame: uint32(f), Follows: uint32(f - 1), Forward: 127, Subframe: commands.NoSubframe}, 1.0/60, f)
	}
	if m.Position[1] < -0.05 || m.Position[1] > 0.3 {
		t.Fatalf("below: feet at %.3f, want on the floor", m.Position[1])
	}
	if m.Position[2] < 0.5 {
		t.Fatalf("below: body at z %.3f, want it moved forward", m.Position[2])
	}
}
