// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/roles"
)

// Catches: class 13's casts missing a map object more than the tick's 6 m below the feet. The floor cast reaches +0x1C + 1
// below the middle and meets the moving platforms the client has there (dm3 z1, Volskaya, 2026-11-26: Meteor Strike's column rose
// 2.53 m as platform 0x80000534 passed under it, for the 60 frames of the pass, where the server's tick had asked for the objects
// within 6 m of feet 19 m up and stayed at the pit's height).
func TestTopDownStepMeetsAnObjectFarBelow(t *testing.T) {
	t.Parallel()
	const slabY = 8.0
	slab := contacts.NewObstacleShape(collision.SoupMesh([]collision.Triangle9{
		{-3, slabY, -3, -3, slabY, 3, 3, slabY, 3},
		{-3, slabY, -3, 3, slabY, 3, 3, slabY, -3},
	}, []uint16{collision.Kept, collision.Kept}, []uint16{0, 0}), nil, 0)
	run := func(withSlab bool) float64 {
		ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
		m := ms.New([3]float64{0, 0, 0}, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
		on := false
		m.SetObjects(func(at [3]float64, reach float64) []contacts.Obstacle {
			if !on || at[0] < -3-reach || at[0] > 3+reach || at[2] < -3-reach || at[2] > 3+reach || at[1] < slabY-reach || at[1] > slabY+reach {
				return nil // the box round the slab is out of reach, as solidsFor asks
			}
			return []contacts.Obstacle{{Shape: slab}}
		})
		step := func(f int) {
			m.Step(commands.Command{Frame: uint32(f), Follows: uint32(f - 1), Subframe: commands.NoSubframe}, 1.0/60, f)
		}
		for f := 1; f <= 10; f++ {
			step(f)
		}
		m.StartTopDown(TopDownFields{Height: 20, Floor: TopDownNoFloor})
		for f := 11; f <= 20; f++ {
			step(f)
		}
		if m.Position[1] < slabY+6 {
			t.Fatalf("the column's feet at %.3f before the slab came, want above %.1f (more than the tick's 6 m over it)", m.Position[1], slabY+6)
		}
		on = withSlab
		for f := 21; f <= 30; f++ {
			step(f)
		}
		return m.Position[1]
	}
	plain, over := run(false), run(true)
	if over < plain+slabY-1 {
		t.Fatalf("over the slab at %.0f m the column's feet are at %.3f, over the floor alone at %.3f: want it raised by the slab's height", slabY, over, plain)
	}
}
