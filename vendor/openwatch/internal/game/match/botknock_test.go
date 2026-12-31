// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// A push on a training bot flies it with a mover of its body: it goes up and away under gravity, comes down on the floor and
// is given back to its walk, where the combat returned at once for a target with no mover.
func TestAPushFliesATrainingBotAndItLandsOnItsFloor(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	if len(m.bots) == 0 {
		t.Skip("no training bot in the data")
	}
	b := m.bots[0]
	start := b.Position
	mv := (arena{m}).BotMover(b)
	if mv == nil {
		t.Fatal("the bot's body has no mover to take a push")
	}
	mv.KnockFrom(func([3]float64) ([3]float64, bool) { return [3]float64{6, 5, 0}, true })
	top, carried := start[1], false
	var landed [3]float64
	for range 62 * 4 {
		a.step()
		top = math.Max(top, b.Position[1])
		if b.Carried() {
			carried = true
		} else if carried && landed == ([3]float64{}) {
			landed = b.Position // where the flight ends: afterwards its graph may walk it back to its post (0816083A distance)
		}
	}
	if !carried || top < start[1]+0.5 {
		t.Fatalf("the pushed bot was never carried (%v) or rose only to %.2f from %.2f", carried, top, start[1])
	}
	if b.Carried() {
		t.Fatalf("the bot is still in its flight 4 s after the push, at %v", b.Position)
	}
	if math.Hypot(landed[0]-start[0], landed[2]-start[2]) < 1 || math.Abs(landed[1]-start[1]) > 0.1 {
		t.Errorf("the bot came down at %v from %v: not away on its floor", landed, start)
	}
}

// A training bot a state's MoveTo carried (a Chain Hook's pull, moveBot) falls from rest when the carry ends. The frames of the
// carry were not its mover's to run: its first step after them ran them all on the last command, and the bot dropped the carry's
// whole time of gravity in one tick (0.6-0.9 m in the user's Practice Range run, 2026-11-21).
func TestACarriedTrainingBotFallsFromRestWhenTheCarryEnds(t *testing.T) {
	t.Parallel()
	a := newBenchWith(t, practice([2]int{1, 1}), nil)
	m := a.m
	if len(m.bots) == 0 {
		t.Skip("no training bot in the data")
	}
	b := m.bots[0]
	if m.botMover(b) == nil {
		t.Fatal("the bot's body has no mover")
	}
	start := b.Position
	for i := range 25 {
		m.moveBot(b, [3]float64{start[0], start[1] + 3 + 0.1*float64(i), start[2]}, m.tick)
		a.step()
	}
	top := b.Position[1]
	a.step() // the first tick the mover steps again
	if drop := top - b.Position[1]; drop > 0.05 || b.Velocity[1] < -1 {
		t.Errorf("the first free tick dropped the bot %.2f m at %.2f m/s: not a fall from rest", drop, b.Velocity[1])
	}
}
