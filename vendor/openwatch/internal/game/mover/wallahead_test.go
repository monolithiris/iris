// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/roles"
)

// The wall test's trial moves the body's capsule its reach ahead in steps and answers how much of the way
// it got along the way: a body facing a wall 2 m off gets its radius short of it, 1.5 of 2.5 m; along the wall it gets all of it.
func TestTheWallTrialGetsTheShareOfTheWayToAWall(t *testing.T) {
	t.Parallel()
	const wall, size = 2.0, 50.0
	world := collision.NewWorld([]collision.Triangle9{
		{-size, 0, -size, -size, 0, size, size, 0, size}, {-size, 0, -size, size, 0, size, size, 0, -size}, // the floor
		{wall, 0, -size, wall, size, size, wall, size, -size}, {wall, 0, -size, wall, 0, size, wall, size, size}, // the wall, facing -x
	}, nil, nil, "wall", nil)
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{}, 16384, world, DefaultData(), 0x8) // facing +x
	got, ok := m.WallProgress(WallTrial{Reach: 2.5, Steps: 4})
	if !ok {
		t.Fatal("no trial on a map")
	}
	if math.Abs(got-0.6) > 0.01 {
		t.Fatalf("the trial into the wall got %v of the way, want 0.6 (1.5 of 2.5 m)", got)
	}
	along, _ := m.WallProgress(WallTrial{Direction: [3]float64{0, 0.3, 1}, HasDirection: true, Reach: 2.5, Steps: 4})
	if math.Abs(along-1) > 1e-3 {
		t.Fatalf("the trial along the wall got %v of the way, want 1", along)
	}
	if m.Position != [3]float64{} {
		t.Fatalf("the trial moved the body to %v", m.Position)
	}
}

func TestTheWallTrialIncludesDoorsWhenItSkipsCharacters(t *testing.T) {
	t.Parallel()
	world := collision.FlatWorld(0, 50)
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{}, 16384, world, DefaultData(), collision.Team0)
	m.SetObstacles([]contacts.Obstacle{{A: contacts.V3{1, 0.5, 0}, B: contacts.V3{1, 1.5, 0}, Radius: 0.25, Mask: collision.Kept}})
	wall := collision.SoupMesh([]collision.Triangle9{
		{2, 0, -5, 2, 5, 5, 2, 5, -5},
		{2, 0, -5, 2, 0, 5, 2, 5, 5},
	}, []uint16{collision.Kept, collision.Kept}, []uint16{0, 0})
	door := contacts.NewObstacleShape(wall, nil, 0)
	open := true
	m.SetObjects(func(_ [3]float64, _ float64) []contacts.Obstacle {
		if open {
			return nil
		}
		return []contacts.Obstacle{{Shape: door}}
	})
	trial := WallTrial{Reach: 2.5, Steps: 4, NoBodies: true}
	if got, known := m.WallProgress(trial); !known || math.Abs(got-1) > 1e-3 {
		t.Fatalf("with the door open and character ignored, progress = %.3f (known=%v), want 1", got, known)
	}
	open = false
	m.Step(commands.Command{Frame: 1, Yaw: 16384}, 0.016, 1)
	liveReach := m.nearReach
	if got, known := m.WallProgress(trial); !known || math.Abs(got-0.6) > 0.01 {
		t.Fatalf("with the door closed, progress = %.3f (known=%v), want 0.6", got, known)
	}
	if m.nearReach != liveReach {
		t.Fatalf("trial changed the live mover's obstacle reach from %.1f to %.1f", liveReach, m.nearReach)
	}
}
