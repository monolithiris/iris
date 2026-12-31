// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/commands"
)

// quantaShooter is a shooter whose client runs 16 ms frames.
type quantaShooter struct{ Combatant }

func (quantaShooter) Quanta() int { return 16000 }

// A shooter whose client claims more view delay than the rewind cap has its shot tested at the cap: a target that stepped behind
// cover 16 ticks (256 ms) before the shot's frame is met in the open under the whole 300 ms claim, and behind its cover under the
// client's own limit of 250 ms. Catches: hits behind walls (user, 2026-12-07); and a default under the client's limit, which lost the
// hits its shooter saw (issue 671).
func TestAShotIsRewoundNoFurtherThanTheRewindCap(t *testing.T) {
	history := map[uint32][]historyEntry{7: {
		{tick: 970, feet: Vec{0, 0, 0}},  // in the open
		{tick: 983, feet: Vec{0, 0, 0}},  // the last tick in the open
		{tick: 984, feet: Vec{5, 0, 0}},  // behind cover
		{tick: 1000, feet: Vec{5, 0, 0}}, // and still there at the shot
	}}
	shooter := quantaShooter{}
	shot := commands.Command{Frame: 1000, Extra: 300, Subframe: 255} // a 300 ms view delay, no sub-frame lead
	target := Target{Entity: 7, Feet: Vec{5, 0, 0}}
	cases := []struct {
		name     string
		cap      func() float64
		wantTick float64
		wantFeet Vec
	}{
		{"no cap (switch off)", func() float64 { return bodyscript.RewindCapSeconds("off") }, 981.25, Vec{0, 0, 0}},
		{"the default cap", func() float64 { return bodyscript.RewindCapSeconds("") }, 984.375, Vec{5, 0, 0}},
		{"a cap over the claim", func() float64 { return bodyscript.RewindCapSeconds("400") }, 981.25, Vec{0, 0, 0}},
		{"no cap given", nil, 981.25, Vec{0, 0, 0}},
	}
	for _, tc := range cases {
		c := &Combat{history: history, cfg: Config{RewindCap: tc.cap}}
		view := c.viewTick(shooter, shot)
		if view != tc.wantTick {
			t.Errorf("%s: view tick %v, want %v", tc.name, view, tc.wantTick)
		}
		if got := c.seenBy(nil, target, view).Feet; got != tc.wantFeet {
			t.Errorf("%s: target tested at %v, want %v", tc.name, got, tc.wantFeet)
		}
	}
	// a predicted projectile's flight casts at the bodies the capped delay behind: 200 ms is 12.5 frames
	c := &Combat{cfg: Config{RewindCap: func() float64 { return 0.2 }}}
	if got := c.viewDelay(shooter, shot); got != 0.2 {
		t.Errorf("view delay %v under a 200 ms cap, want 0.2", got)
	}
}

func TestTheRewindCapSwitchReadsMillisecondsOrOff(t *testing.T) {
	for value, want := range map[string]float64{"": 0.25, "off": 0, "150": 0.15, " 200 ": 0.2, "0": 0.25, "-5": 0.25, "x": 0.25} {
		if got := bodyscript.RewindCapSeconds(value); got != want {
			t.Errorf("%s=%q is a cap of %v s, want %v", bodyscript.EnvRewindCap, value, got, want)
		}
	}
}
