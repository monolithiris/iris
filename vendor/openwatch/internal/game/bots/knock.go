// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package bots

// A knockback moves a training bot with a mover of its body outside this package (match/botknock.go), after
// commit c6a7e5c6 (bots/knock.go): the walk is held while that body carries it (Place), and given back where it
// comes down (Landed).

// Place puts the bot where a physics body outside this package (a mover that flies it after a knockback) has it at tick: its
// position, velocity and the body's movement flags. The walk is held while it is carried, and the ticks it was carried are not
// walked after.
func (b *Bot) Place(position, velocity [3]float64, flags uint32, tick int) {
	if b.Dead {
		return
	}
	if b.Position != position || b.Velocity != velocity {
		t := tick
		b.movedTick = &t
	}
	b.Position, b.Velocity, b.flightFlags = position, velocity, flags
	b.carried = true
	b.keys, b.pace, b.held = false, 0, [2]int{}
	t := tick
	b.lastTick = &t
}

// Carried reports whether a body outside the package moves the bot (Place).
func (b *Bot) Carried() bool { return b.carried }

// Landed gives the walk back after a carried flight: it stands where it came down, and the point its AI's move names, if any,
// is walked to again from there (its way found anew from where it stands).
func (b *Bot) Landed(tick int) {
	b.carried, b.flightFlags = false, 0
	b.Velocity = [3]float64{}
	b.pace, b.keys, b.held = 0, false, [2]int{}
	b.target, b.reached, b.way = nil, nil, nil
	b.start, b.legFrom = b.Position, b.Position
	t := tick
	b.movedTick, b.lastTick = &t, &t
}
