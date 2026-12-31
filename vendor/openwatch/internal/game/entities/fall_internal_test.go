// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// floorHost is a Host over a flat floor at height 0 with the client's world gravity (mover.world_gravity 10 m/s^2).
type floorHost struct{ Host }

func (floorHost) FloorBelow(at expr.Vec3) (float64, uint32, bool) { return 0, 0, at.Y >= 0 }
func (floorHost) Gravity() float64                                { return 10 }

// Winston's Barrier Projector (0xFA n26 makes the dome 0x1C3 0.1 m over his base position, STUConfigVarGetEntityBasePosition: his feet plus his
// body offset, with m_restitution 0.5): made from the floor it drops the half metre or so to it within about half a second; made in
// the air it drops, frame by frame, to the floor; either way its point rests on the floor (s160: it moves as a point, its
// STUSimpleMovementComponent m_radius 0; user, live w153: "using it on floor just deploys. Using it in air means it drops").
// The client draws the dome from its movement records (STUMirroredAnimComponent, match.madeMovements), so each frame's place is what it
// shows. Catches: a falling made entity that stays where it is made (no Set.fall), one made in the air put on the floor at once
// (wd1's 69fbfc20: no visible drop), or one resting over the floor (s160, live 7cc6ed57: 0.1 m up).
func TestAMadeEntityThatFallsDropsFromTheAirAndDeploysAtOnceOnTheFloor(t *testing.T) {
	t.Parallel()
	s := &Set{cfg: Config{Host: floorHost{}}}
	ground := &Entity{Position: expr.Vec3{Y: 0.6}, fallScale: 0.5}
	air := &Entity{Position: expr.Vec3{X: 5, Y: 3.1}, fallScale: 0.5}
	s.list = []*Entity{ground, air}
	var ys []float64
	for f := 1; f <= 90; f++ {
		s.frame = f
		s.fall()
		if f == 32 && ground.Position.Y != 0 {
			t.Errorf("frame %d: the dome made from the floor is at %.3f, want it on the floor (0) within half a second", f, ground.Position.Y)
		}
		ys = append(ys, air.Position.Y)
	}
	if ys[0] < 3.0 {
		t.Errorf("the dome made in the air is at %.3f after one frame: put down at once, not dropped", ys[0])
	}
	if ys[20] >= ys[0] || ys[20] <= 0 {
		t.Errorf("after 21 frames the dome made in the air is at %.3f (first %.3f): not falling", ys[20], ys[0])
	}
	if last := ys[len(ys)-1]; last != 0 {
		t.Errorf("after 90 frames the dome made in the air is at %.3f, want it landed on the floor (0)", last)
	}
	t.Logf("air drop: %.3f %.3f %.3f %.3f", ys[0], ys[20], ys[40], ys[89])
}
