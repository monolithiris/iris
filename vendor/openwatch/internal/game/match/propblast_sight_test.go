// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Catches: a blast breaking only the props it sees. The client's physics explosion (: from a PhysicsExplosion's begin
// and from projectile) takes the bodies an overlap of its box finds and hands each prop's
// model to the explosion form, which tests the zone's health, its damage level and the distance
// to the blast and casts no ray; so a fence the floor hides from a blast under it still breaks. Assisted: the fence is the
// test's own and the blast is placed.
func TestABlastBreaksAPropTheMapHidesFromIt(t *testing.T) {
	t.Parallel()
	game := practice([2]int{1, 0})
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Collision = stageLibrary(t, game) }, sceneHero{"Alpha", tankHero, 0})
	a := s.order[0]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.drive(0.5, actor{a, steady(input{})})
	if s.a.m.baseWorld() == nil {
		t.Fatal("the scene has no map to hide the fence")
	}
	fence := standFence(s, a, 1, 25, 0)
	fence.low[1] += 0.5 // its foot over the floor, so the floor stands between it and the blast
	at := a.mover.Position
	under := expr.Vec3{X: at[0], Y: at[1] - 1, Z: at[2] + 1.1}
	if d, _, hit := s.a.m.baseWorld().RayHit([3]float64{under.X, under.Y, under.Z}, [3]float64{0, 1, 0}, 1.5, collision.Shots, nil); !hit || d > 1.2 {
		t.Fatalf("no floor between the blast under it and the fence (ray: %v at %.2f)", hit, d)
	}
	s.a.m.blastProps(nodes.Explosion{Position: under, Radius: 3, PropDamage: 30})
	if !fence.broken {
		t.Fatalf("the fence over the blast, the floor between them, is whole (health %v)", s.a.m.props.Zones[900001].Health)
	}
}
