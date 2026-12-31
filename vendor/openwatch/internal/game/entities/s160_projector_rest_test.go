// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"math"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

// floorAt is the world over a flat floor at height y with the client's world gravity (mover.world_gravity 10 m/s^2).
type floorAt struct {
	*host
	y float64
}

func (f floorAt) FloorBelow(at expr.Vec3) (float64, uint32, bool) { return f.y, 0, at.Y >= f.y }
func (floorAt) Gravity() float64                                  { return 10 }

// Winston's Barrier Projector 003:1C3 (0xFA n26: made 0.1 m over his base position, m_restitution 0.5) moves as a point
// (STUSimpleMovementComponent m_radius 0): made from the floor (0.6 m up: his feet, his body offset, 0.1) or 3 m up, it drops
// and rests with its point (the dome's centre, the projector effect's) on the floor. Catches: the projector resting the 0.1 m
// it is made over his base position above the floor (s160, user live 7cc6ed57: "floats above the floor slightly"), and the
// drop from the air lost.
func TestWinstonsProjectorRestsWithItsPointOnTheFloor(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	const floor = 2.25
	h := floorAt{host: &host{health: map[uint32][3]float64{}}, y: floor}
	// one set each: a master holds one projector (pet limit), so a second one would take the first away
	set := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store, Host: h, FrameMS: 16}, 0)
	airSet := entities.New(entities.Config{Names: scripttest.Names(), Graphs: store, Host: h, FrameMS: 16}, 0)
	const projector = guidname.EntityBarrierProjector
	ground, ok := set.MakeEntity(nodes.Making{Maker: body, Definition: projector, Position: expr.Vec3{Y: floor + 0.6}, Fall: 0.5, Unshown: true})
	if !ok {
		t.Fatal("projector not made")
	}
	air, _ := airSet.MakeEntity(nodes.Making{Maker: body, Definition: projector, Position: expr.Vec3{X: 20, Y: floor + 3.1}, Fall: 0.5, Unshown: true})
	set.Step(1)
	airSet.Step(1)
	first := airSet.Get(air).Position.Y
	if first < floor+3 {
		t.Errorf("made 3 m up the projector is at %.3f after one frame: put down at once, not dropped", first)
	}
	for f := 2; f <= 120; f++ {
		set.Step(f)
		airSet.Step(f)
	}
	if y := airSet.Get(air).Position.Y; math.Abs(y-floor) > 0.01 {
		t.Errorf("made 3 m up the projector rests at %.3f, want the floor %.2f", y, floor)
	}
	if y := set.Get(ground).Position.Y; math.Abs(y-floor) > 0.01 {
		t.Errorf("made from the floor the projector rests at %.3f, want the floor %.2f", y, floor)
	}
}
