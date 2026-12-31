// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"math"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// A record of an AI-controlled entity carries its aim points (the seventh optional sub-structure, state +0x140) and the flag
// 0x40000 that the client's weapon aim system reads them under: a turret's records
// had none, so the client aimed its weapon entry (and the head its aim parameter updater turns) nowhere. Without points the
// flag is left out even when the state's flags have it.
func TestTheAimPointsGoWithTheirFlag(t *testing.T) {
	t.Parallel()
	tick := uint32(5000)
	for _, c := range []struct {
		name  string
		aim   [][3]float64
		flags uint32
		want  uint32
	}{
		{"one point", [][3]float64{{0.6, -0.1, 0.8}}, 0, 0x40000},
		{"two points, a zero axis", [][3]float64{{0, 0, 1}, {0.70710677, 0, -0.70710677}}, 0x400, 0x40400},
		{"none", nil, 0x40400, 0x400},
	} {
		state := &world.Movement{Position: [3]float64{1, 2, 3}, Flags: c.flags, Aim: world.NewAimPoints(c.aim)}
		w, err := world.MovementRecord(state, &tick)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		data, _ := w.Bytes()
		got, err := readMovementRecord(bits.NewReader(data))
		if err != nil {
			t.Fatalf("%s: read back: %v", c.name, err)
		}
		if got.Flags != c.want {
			t.Errorf("%s: flags %#x, want %#x", c.name, got.Flags, c.want)
		}
		if got.Aim.Count != len(c.aim) {
			t.Fatalf("%s: %d points, want %d", c.name, got.Aim.Count, len(c.aim))
		}
		for i := range c.aim {
			for k := range 3 {
				if float32(got.Aim.Points[i][k]) != float32(c.aim[i][k]) {
					t.Errorf("%s: point %d = %v, want %v", c.name, i, got.Aim.Points[i], c.aim[i])
				}
			}
		}
		if got.Position != state.Position {
			t.Errorf("%s: place %v after the points, want %v", c.name, got.Position, state.Position)
		}
	}
}

// A pawn's aim parameter updater takes its numbers from the movement state's animation block (+0x180; set 0x996's turret): the
// client answers parameters 0x88 and 0x89 only from there, so a head stays where it spawned without it. The byte
// grid is the client's: the values read back within a step, and what follows the block still reads.
func TestTheAimPoseGoesInTheAnimationBlock(t *testing.T) {
	t.Parallel()
	tick := uint32(5000)
	for _, want := range []world.AimPose{
		{Present: true, Yaw: 0.5, Pitch: -0.25, Dead: true},
		{Present: true, Yaw: -1, Pitch: 1},
		{},
	} {
		state := &world.Movement{Position: [3]float64{1, 2, 3}, Fall: 2.5, Pose: want}
		w, err := world.MovementRecord(state, &tick)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := w.Bytes()
		got, err := readMovementRecord(bits.NewReader(data))
		if err != nil {
			t.Fatalf("%+v: read back: %v", want, err)
		}
		if got.Pose.Present != want.Present || got.Pose.Dead != want.Dead ||
			math.Abs(float64(got.Pose.Yaw-want.Yaw)) > 1.0/127 || math.Abs(float64(got.Pose.Pitch-want.Pitch)) > 1.0/127 {
			t.Errorf("pose %+v, want %+v", got.Pose, want)
		}
		if got.Fall != state.Fall {
			t.Errorf("%+v: fall %v after the block, want %v", want, got.Fall, state.Fall)
		}
	}
}
