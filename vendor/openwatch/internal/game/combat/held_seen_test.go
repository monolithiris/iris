// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/vec"
)

// A barrier an Attach holds at its holder's bone is met where the shooter's client has it: on its holder rewound to the view, with its
// present place and turn relative to him (heldSeen), not from its own kept places. The holder stood 2 m back along x and faced a
// quarter turn less at the view tick; the barrier's own history (here a stale place of an earlier raise) is not read.
func TestAHeldBarrierIsMetWhereItsHolderIsRewound(t *testing.T) {
	const holder, barrier = 5, 7
	c := &Combat{history: map[uint32][]historyEntry{
		holder:  {{tick: 100, feet: Vec{-2, 0, 0}, yaw: -math.Pi / 2}, {tick: 110, feet: Vec{0, 0, 0}, yaw: 0}},
		barrier: {{tick: 100, feet: Vec{40, 0, 0}}, {tick: 110, feet: Vec{0, 1, 1}}},
	}}
	var from, along Vec
	held := Target{Entity: barrier, Holder: holder, Feet: Vec{0, 1, 1}, Pet: true,
		Hull: func(origin, direction Vec, _ float64) (float64, bool) {
			from, along = origin, direction
			return 1, true
		},
	}
	shown := c.seen(held, 100)
	// 1 m ahead of him (+z) a quarter turn back is 1 m along -x of where he stood.
	if want := (Vec{-3, 1, 0}); vec.Length(vec.Sub(shown.Feet, want)) > 1e-9 {
		t.Fatalf("held barrier rewound to %v, want %v on its rewound holder", shown.Feet, want)
	}
	// A ray from 5 m out in front of it then (-x) is tested 5 m out in front of it now (+z), along the way it faces now.
	shown.Hull(Vec{-8, 1, 0}, Vec{1, 0, 0}, 9)
	if vec.Length(vec.Sub(from, Vec{0, 1, 6})) > 1e-9 || vec.Length(vec.Sub(along, Vec{0, 0, -1})) > 1e-9 {
		t.Errorf("the ray is tested from %v along %v, want from {0 1 6} along {0 0 -1}", from, along)
	}
	if now := c.seen(held, 110); vec.Length(vec.Sub(now.Feet, held.Feet)) > 1e-9 {
		t.Errorf("at the present tick the held barrier moved to %v", now.Feet)
	}
}

// A made entity an Attach holds on something with no kept places (a payload, a map object) is rewound by its own kept places, as a
// free one is, not left where it stands now. Fails when heldSeen answers for a holder it knows nothing of.
func TestAHeldEntityWithAnUnkeptHolderKeepsItsOwnRewind(t *testing.T) {
	const holder, barrier = 5, 7
	c := &Combat{history: map[uint32][]historyEntry{
		barrier: {{tick: 100, feet: Vec{-1, 0, 0}}, {tick: 110, feet: Vec{0, 1, 1}}},
	}}
	held := Target{Entity: barrier, Holder: holder, Feet: Vec{0, 1, 1}, Pet: true}
	if got := c.seen(held, 100).Feet; got != (Vec{-1, 0, 0}) {
		t.Errorf("held on an unkept holder, rewound to %v, want its own kept place {-1 0 0}", got)
	}
}

// A held barrier is rewound no further back than its holder's rewind floor (STUStatescriptActionBlockRewinding on the holder) nor
// its own: the holder is sampled at the later of the view tick and the two floors. Fails when heldSeen samples the holder at the
// view tick (the floors dropped).
func TestAHeldBarrierKeepsItsHoldersAndItsOwnRewindFloor(t *testing.T) {
	const barrier = 7
	holderOf := newTeamed(0, 5, 1)
	own := newTeamed(1, 9, 1)      // a script for the barrier's own component
	at := func(tick float64) Vec { // the holder walks 2 m along +x and turns a quarter from tick 100 to 110; the barrier 1 m ahead, 1 up
		share := (110 - tick) / 10
		x, turn := -2*share, -math.Pi/2*share
		return Vec{x + math.Sin(turn), 1, math.Cos(turn)}
	}
	for _, tc := range []struct {
		name          string
		holder, inner int
		want          float64
	}{
		{"no floors", 0, 0, 100},
		{"the holder's floor", 105, 0, 105},
		{"its own floor", 0, 108, 108},
	} {
		holderOf.script.Comp.RewindFloor, own.script.Comp.RewindFloor = tc.holder, tc.inner
		c := &Combat{
			cfg: Config{Arena: standingArena{players: []Combatant{standingPlayer{teamed: holderOf}}}},
			history: map[uint32][]historyEntry{
				5: {{tick: 100, feet: Vec{-2, 0, 0}, yaw: -math.Pi / 2}, {tick: 110, feet: Vec{0, 0, 0}, yaw: 0}},
			},
		}
		script := own.script
		held := Target{Entity: barrier, Holder: 5, Feet: Vec{0, 1, 1}, Pet: true, PetScript: func() *driver.BodyScript { return script }}
		if got, want := c.seen(held, 100).Feet, at(tc.want); vec.Length(vec.Sub(got, want)) > 1e-9 {
			t.Errorf("%s: the held barrier rewound to %v, want %v (its holder at tick %v)", tc.name, got, want, tc.want)
		}
	}
}
