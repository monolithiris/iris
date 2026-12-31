// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package commands

import (
	"math"
	"testing"
)

// Catches (#769): a shot sent where the crosshair never was passing, and an honest click moved.
func TestAClickOffTheCrosshairsWayIsPutOnIt(t *testing.T) {
	deg := func(d float64) int { return int(int16(int(math.Round(d / degreesPerUnit)))) }
	for _, tc := range []struct {
		name                 string
		fromYaw, fromPitch   float64
		yaw, pitch           float64
		clickYaw, clickPitch float64
		frames               uint32
		held                 bool
		wantYaw, wantPitch   float64 // of a click that is moved
	}{
		{name: "still, on the crosshair", yaw: 0, clickYaw: 0, frames: 1},
		{name: "in a turn", yaw: 40, clickYaw: 25, frames: 1},
		{name: "in a turn, a little off its way", yaw: 40, clickYaw: 25, clickPitch: 1.2, frames: 1},
		{name: "in a turn over the half turn", fromYaw: 170, yaw: -170, clickYaw: 178, frames: 1},
		{name: "off the bend of a fast turn", yaw: 16, clickYaw: 8, clickPitch: 3.6, frames: 1},
		{name: "off a still crosshair", clickYaw: 12, clickPitch: 3, frames: 1, held: true},
		{name: "behind the player", clickYaw: 175, frames: 1, held: true},
		{name: "beside the way of a turn", yaw: 40, clickYaw: 20, clickPitch: -12, frames: 1, held: true, wantYaw: 20},
		{name: "past the end of a turn", yaw: 10, clickYaw: 30, frames: 1, held: true, wantYaw: 10},
		{name: "past the half turn", fromYaw: 170, yaw: -170, clickYaw: -150, frames: 1, held: true, wantYaw: -170},
		{name: "a yaw that covers little as the aim is steep", fromPitch: 88, pitch: 88, clickYaw: 20, clickPitch: 88, frames: 1},
		{name: "in a turn over a hole", yaw: 20, clickYaw: 10, clickPitch: 15, frames: 4},
		{name: "off a still crosshair over a hole", clickYaw: 12, frames: 4, held: true},
	} {
		before := Command{Frame: 100, Yaw: deg(tc.fromYaw), Pitch: deg(tc.fromPitch)}
		c := Command{Frame: 100 + tc.frames, Yaw: deg(tc.yaw), Pitch: deg(tc.pitch), ClickYaw: deg(tc.clickYaw), ClickPitch: deg(tc.clickPitch), HasClick: true}
		sent := c
		off, held := c.HoldClick(before)
		if held != tc.held {
			t.Errorf("%s: moved %v (%.2f degrees off), want %v", tc.name, held, off, tc.held)
			continue
		}
		want := sent
		if held {
			want.ClickYaw, want.ClickPitch = deg(tc.wantYaw), deg(tc.wantPitch)
		}
		if dy, dp := int16(c.ClickYaw-want.ClickYaw), int16(c.ClickPitch-want.ClickPitch); dy < -1 || dy > 1 || dp < -1 || dp > 1 {
			t.Errorf("%s: the shot goes to %d, %d, want %d, %d", tc.name, c.ClickYaw, c.ClickPitch, want.ClickYaw, want.ClickPitch)
		}
		if c.Yaw != sent.Yaw || c.Pitch != sent.Pitch {
			t.Errorf("%s: the crosshair moved", tc.name)
		}
	}
	if off, held := (&Command{Frame: 101, Yaw: 5000}).HoldClick(Command{Frame: 100}); off != 0 || held {
		t.Errorf("a command without a click: %.2f degrees off, moved %v", off, held)
	}
}
