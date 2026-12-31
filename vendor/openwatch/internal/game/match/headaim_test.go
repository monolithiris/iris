// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/world"
)

// Catches: STUConfigVarGetAIFacingVector not giving the way the
// turret's head points: the aim updater's yaw and pitch, as the client has them from the record's pose bytes, turned through
// the entity's transform. A yaw-only turret aiming at a point gets back the way to that point (to the pose bytes' grid).
func TestHeadAimIsThePosedHeadInTheWorld(t *testing.T) {
	t.Parallel()
	const turretYaw = 0.7
	rot := [4]float32{0, float32(math.Sin(turretYaw / 2)), 0, float32(math.Cos(turretYaw / 2))}
	aim := [3]float64{math.Sin(1.9) * math.Cos(0.3), math.Sin(0.3), math.Cos(1.9) * math.Cos(0.3)} // world yaw 1.9, pitch 0.3 up
	turn := math.Remainder(math.Atan2(aim[0], aim[2])-turretYaw, 2*math.Pi)
	pose := world.AimPose{Present: true, Yaw: float32(turn / math.Pi), Pitch: float32(math.Asin(aim[1]) / (math.Pi / 2))}
	got := headAimOf(rot, pose)
	for i, want := range aim {
		g := [3]float64{float64(got.X), float64(got.Y), float64(got.Z)}[i]
		if math.Abs(g-want) > 0.02 {
			t.Fatalf("head aim %v, want %v (axis %d)", got, aim, i)
		}
	}
	// a pose with no aim (or a dead turret's): the angles 0, the entity's own forward
	got = headAimOf(rot, world.AimPose{Present: true, Dead: true})
	if math.Abs(float64(got.X)-math.Sin(turretYaw)) > 1e-5 || math.Abs(float64(got.Y)) > 1e-5 || math.Abs(float64(got.Z)-math.Cos(turretYaw)) > 1e-5 {
		t.Fatalf("dead head aim %v, want the forward of yaw %v", got, turretYaw)
	}
}

func TestTorbjornsTurretHeadAimsHorizontallyFromASlope(t *testing.T) {
	turret, _, _, _ := torbScene(t, 1.5, func(s *scene, e *entities.Entity, elapsed float64) {
		if elapsed != 1.5 || e == nil {
			return
		}
		s.a.m.made.StandOn(e.ID, [3]float64{0, math.Sqrt(0.75), 0.5})
		aim := world.NewAimPoints([][3]float64{{0, 0, 1}})
		got := headAimOf(e.Rotation(), s.a.m.madeAimPose(e, aim))
		if math.Abs(got.Y) > 0.02 || got.Z < 0.98 {
			t.Errorf("sloped turret aim is %v, want {0 0 1}", got)
		}
	})
	if turret == nil {
		t.Fatal("Torbjorn did not deploy a turret")
	}
}
