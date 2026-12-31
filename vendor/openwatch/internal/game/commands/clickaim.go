// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package commands

import "math"

// A click's aim may lie clickSlack degrees off the crosshair's way through its frame, and clickBend of the frame's turn more, as a fast
// turn is no straight line. MEASURED on a live server's 400 input recordings of 2026-12-30: 54,479 clicks of 54 players. These two
// leave out about 40 of them, all of three players with shots up to 72 degrees off a crosshair that all but stood. The furthest of anyone
// else is 3.6 degrees, in a turn of 15.9.
const (
	clickSlack = 1.5
	clickBend  = 0.2
)

const degreesPerUnit = 360.0 / 65536

// HoldClick puts the click's aim on the crosshair's way from the command before to this one when it lies further off it than an honest
// client's does (#769): the crosshair passes the aim of its click, so a shot sent elsewhere is a cheat's. The shot then goes to the
// place of that way nearest to the aim sent. It returns how many degrees the click lay off the way, and whether it was moved.
//
// Over a hole in the frames the way between the two is not known, so the click may lie off it by as much as the crosshair turned besides.
func (c *Command) HoldClick(before Command) (off float64, held bool) {
	if !c.HasClick {
		return 0, false
	}
	short := func(a, b int) float64 { return float64(int16(a-b)) * degreesPerUnit } // the short way round
	level := math.Abs(math.Cos(float64(c.Pitch) * degreesPerUnit * math.Pi / 180))  // a turn covers less the steeper the aim
	turnX, turnY := short(c.Yaw, before.Yaw)*level, short(c.Pitch, before.Pitch)
	clickX, clickY := short(c.ClickYaw, before.Yaw)*level, short(c.ClickPitch, before.Pitch)
	length, share := math.Hypot(turnX, turnY), 0.0
	if length > 0 {
		share = min(1, max(0, (clickX*turnX+clickY*turnY)/(length*length)))
	}
	off = math.Hypot(clickX-share*turnX, clickY-share*turnY)
	limit := clickSlack + clickBend*length
	if c.Frame-before.Frame != 1 {
		limit += length
	}
	if off <= limit {
		return off, false
	}
	c.ClickYaw = int(int16(before.Yaw + int(math.Round(share*float64(int16(c.Yaw-before.Yaw))))))
	c.ClickPitch = int(int16(before.Pitch + int(math.Round(share*float64(int16(c.Pitch-before.Pitch))))))
	return off, true
}
