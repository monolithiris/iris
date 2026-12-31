// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/roles"
)

// The probe's ray tests its hit's normal against the world's up as the engine query gives it, parented or not: the client's
// keeps the record of the nearer of its static and object casts with no frame turned, and dots it with the
// constant up +0xB0. A flat top of the parent stays ground for a body parented to it even when the part's body frame is turned
// far over (Lijiang's spawn-door leaf, stock run 20261107-183310 frames 4249-4300: the client stayed on the leaf).
func TestAParentedBodyStandsOnItsParentsFlatTopWhateverThePartsFrame(t *testing.T) {
	t.Parallel()
	const s, edge = 40.0, 2.0
	world := collision.NewWorld([]collision.Triangle9{{-s, 0, -s, -s, 0, s, s, 0, s}, {-s, 0, -s, s, 0, s, s, 0, -s}}, nil, nil, "pad", nil).WithOverlay(pad{edge: edge})
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{edge + 1, beltTop, 0}, 16384, world, DefaultData(), collision.Mover)
	m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
		return [3]float64{}, props.Quat{0, 0, 0, 1}, entity == 77
	})
	// the part of 77 the top hangs on, its body frame turned 80 degrees about x (far from the body: it is only the frame)
	half := 80.0 / 2 * math.Pi / 180
	turned := contacts.Quat{float32(math.Sin(half)), 0, 0, float32(math.Cos(half))}
	part := contacts.NewObstacleShape(&contacts.Capsule{A: contacts.V3{30, 0, 30}, B: contacts.V3{30, 1, 30}, Radius: 0.3}, nil, 0)
	part.Owner, part.Node, part.Body = 77, 0, &turned
	m.engineBody().SetObstacles([]contacts.Obstacle{{Shape: part}})
	m.parent, m.parentSub = 77, 0
	ground, ok, _ := m.probe(1.0 / 64)
	if !ok || ground.Owner != 77 {
		t.Fatalf("the parented body's probe over the flat top gave ground %v (owner %d), want the top of 77", ok, ground.Owner)
	}
	if ground.Normal[1] < 0.99 {
		t.Fatalf("the top's normal is %v, want the world's up (no part frame turned on the ray's record)", ground.Normal)
	}
}
