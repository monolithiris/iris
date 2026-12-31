// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
)

func TestClampCommandClampsClickPitchToPitchLimit(t *testing.T) {
	t.Parallel()
	m := testMover()
	const maxPitch = 16202 // +-89 degrees in 16-bit angle units

	// Legitimate stock click within +-89 degrees must pass through bit-for-bit untouched.
	normal := commands.Command{
		Frame: 10, Yaw: 1234, Pitch: -4567,
		HasClick: true, ClickYaw: 1300, ClickPitch: 8192,
	}
	if got := m.ClampCommand(normal); got != normal {
		t.Fatalf("normal click altered: got %+v, want %+v", got, normal)
	}

	// Out-of-bounds ClickPitch (+137 deg, -150 deg, +/-32767) must clamp to +-89 degrees.
	for _, tc := range []struct {
		in   int
		want int
	}{
		{25000, maxPitch},
		{32767, maxPitch},
		{-25000, -maxPitch},
		{-32768, -maxPitch},
	} {
		cmd := commands.Command{
			Frame: 11, Yaw: 500, Pitch: tc.in,
			HasClick: true, ClickYaw: 600, ClickPitch: tc.in,
		}
		got := m.ClampCommand(cmd)
		if got.Pitch != tc.want || got.ClickPitch != tc.want {
			t.Errorf("pitch %d: got Pitch=%d ClickPitch=%d, want both %d", tc.in, got.Pitch, got.ClickPitch, tc.want)
		}
		if got.Yaw != 500 || got.ClickYaw != 600 {
			t.Errorf("pitch %d: unexpected yaw change: got (%d,%d)", tc.in, got.Yaw, got.ClickYaw)
		}
	}

	// Nil mover fallback must still clamp ClickPitch safely without panicking.
	var nilMover *Mover
	gotNil := nilMover.ClampCommand(commands.Command{
		Frame: 12, Pitch: 25000, HasClick: true, ClickPitch: -25000,
	})
	if gotNil.Pitch != maxPitch || gotNil.ClickPitch != -maxPitch {
		t.Fatalf("nil mover clamp: got Pitch=%d ClickPitch=%d, want %d/%d", gotNil.Pitch, gotNil.ClickPitch, maxPitch, -maxPitch)
	}
}

func TestViewLockClampsClickAim(t *testing.T) {
	t.Parallel()
	m := testMover()
	rad := math.Pi / 180
	lock := &ViewLock{
		Yaw:       0,
		YawLow:    -15 * rad,
		YawHigh:   15 * rad,
		PitchLow:  -10 * rad,
		PitchHigh: 10 * rad,
	}
	m.TrackViewLock(lock, 10) // active from frame 11

	// Frame 11: ClickYaw at +90 deg (16384) and ClickPitch at +45 deg (8192) must clamp to lock bounds.
	cmd := commands.Command{
		Frame: 11, Yaw: 0, Pitch: 0,
		HasClick: true, ClickYaw: 16384, ClickPitch: 8192,
	}
	got := m.ClampCommand(cmd)
	wantYaw := int(int16(int(roundAway(f32(lock.YawHigh * float64(pitchUnits))))))
	wantPitch := int(int16(int(roundAway(f32(lock.PitchHigh * float64(pitchUnits))))))
	if got.ClickYaw != wantYaw || got.ClickPitch != wantPitch {
		t.Fatalf("ViewLock did not clamp ClickAim: got (%d,%d), want (%d,%d)", got.ClickYaw, got.ClickPitch, wantYaw, wantPitch)
	}
	// Main yaw/pitch inside lock stays untouched.
	if got.Yaw != 0 || got.Pitch != 0 {
		t.Fatalf("ViewLock altered in-bounds view: got (%d,%d), want (0,0)", got.Yaw, got.Pitch)
	}

	// Also verify lockedCommand itself clamps ClickYaw/ClickPitch during Step/tick.
	locked := m.lockedCommand(cmd, 11)
	if locked.ClickYaw != wantYaw || locked.ClickPitch != wantPitch {
		t.Fatalf("lockedCommand did not clamp ClickAim: got (%d,%d), want (%d,%d)", locked.ClickYaw, locked.ClickPitch, wantYaw, wantPitch)
	}
}

func TestSteerConstrainsClickAim(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.Yaw = 4000
	m.Pitch = 1200
	m.TrackSteer(&Steer{Accel: 100, Decay: 100, Cap: 60, Key: [3]int{1, 2, 1}}, 20) // active from frame 21

	cmd := commands.Command{
		Frame: 21, Yaw: -20000, Pitch: 15000,
		HasClick: true, ClickYaw: 25000, ClickPitch: -15000,
	}
	m.Step(cmd, 0.016, 21)
	got := m.ClampCommand(cmd)
	if got.Yaw != m.Yaw || got.Pitch != m.Pitch {
		t.Fatalf("Steer view mismatch: got (%d,%d), want mover (%d,%d)", got.Yaw, got.Pitch, m.Yaw, m.Pitch)
	}
	if got.ClickYaw != m.Yaw || got.ClickPitch != m.Pitch {
		t.Fatalf("Steer did not constrain ClickAim: got (%d,%d), want mover (%d,%d)", got.ClickYaw, got.ClickPitch, m.Yaw, m.Pitch)
	}
}

func TestModViewLimitsClampClickAim(t *testing.T) {
	t.Parallel()
	m := testMover()
	// Pitch mod limits: [-20, +20] degrees.
	m.TrackMods(map[ModKey]ModSpec{
		{1, 1, 1}: {Index: pitchLowMod, Op: OpSet, Value: -20},
		{1, 2, 1}: {Index: pitchHighMod, Op: OpSet, Value: 20},
	}, 30) // active from frame 31

	cmd := commands.Command{
		Frame: 31, Yaw: 0, Pitch: 0,
		HasClick: true, ClickYaw: 1000, ClickPitch: 12000, // ~66 deg, outside +-20 deg mod limit
	}
	m.Step(cmd, 0.016, 31)
	got := m.ClampCommand(cmd)
	wantPitch := int(roundAway(f32(f32(20*float64(degree)) * float64(pitchUnits))))
	if got.ClickPitch != wantPitch {
		t.Fatalf("mod pitch limit did not clamp ClickPitch: got %d, want %d", got.ClickPitch, wantPitch)
	}
	if got.ClickYaw != 1000 {
		t.Fatalf("mod pitch limit unexpectedly changed ClickYaw: got %d, want 1000", got.ClickYaw)
	}
}
