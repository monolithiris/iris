// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/vec"
)

// A made entity that moved is met where the shooter's client drew it: its Hull tests the shapes where they stand now, so the ray is
// moved by what the entity moved since, and the rest of the target stays.
func TestAShotMeetsAMovedBarrierWhereItsClientDrewIt(t *testing.T) {
	c := &Combat{history: map[uint32][]historyEntry{7: {{tick: 100, feet: Vec{0, 0, 0}}, {tick: 110, feet: Vec{10, 0, 0}}}}}
	var thin, grown Vec
	barrier := Target{Entity: 7, Feet: Vec{10, 0, 0}, Pet: true, EndsPierce: true,
		Hull:      func(origin, _ Vec, _ float64) (float64, bool) { thin = origin; return 1, true },
		HullGrown: func(origin, _ Vec, _, _ float64) (float64, bool) { grown = origin; return 1, true },
	}
	seen := c.seen(barrier, 100)
	if seen.Feet != (Vec{0, 0, 0}) {
		t.Errorf("seen at %v, drawn at the origin", seen.Feet)
	}
	if !seen.EndsPierce || !seen.Pet {
		t.Errorf("the target lost its fields: %+v", seen)
	}
	seen.Hull(Vec{1, 2, 3}, Vec{0, 0, 1}, 5)
	if thin != (Vec{11, 2, 3}) {
		t.Errorf("Hull tested from %v, want the ray moved by 10 m to {11 2 3}", thin)
	}
	if seen.HullGrown == nil {
		t.Fatal("seen dropped HullGrown")
	}
	seen.HullGrown(Vec{1, 2, 3}, Vec{0, 0, 1}, 5, 0.5)
	if grown != (Vec{11, 2, 3}) {
		t.Errorf("HullGrown tested from %v, want {11 2 3}", grown)
	}
	seen = c.seen(barrier, 110)
	seen.Hull(Vec{1, 2, 3}, Vec{0, 0, 1}, 5)
	if thin != (Vec{1, 2, 3}) {
		t.Errorf("a barrier that stands where it was drawn: Hull tested from %v", thin)
	}
}

// A barrier tilted since is met as its client drew it: the ray goes through the tilt, about the barrier's feet, a share of it between two
// kept ticks. Its aim is about the x axis, which a yaw alone cannot carry.
func TestAShotMeetsATiltedBarrierAsItsClientDrewIt(t *testing.T) {
	aboutX := func(angle float64) [4]float64 { return [4]float64{math.Sin(angle / 2), 0, 0, math.Cos(angle / 2)} }
	c := &Combat{history: map[uint32][]historyEntry{7: {
		{tick: 100, feet: Vec{10, 0, 0}, turn: aboutX(0)},
		{tick: 110, feet: Vec{10, 0, 0}, turn: aboutX(math.Pi / 2)},
	}}}
	var from, along Vec
	barrier := Target{Entity: 7, Feet: Vec{10, 0, 0}, Turn: aboutX(math.Pi / 2), Pet: true,
		Hull: func(origin, direction Vec, _ float64) (float64, bool) {
			from, along = origin, direction
			return 1, true
		},
	}
	near := func(what string, got, want Vec) {
		t.Helper()
		if d := vec.Length(vec.Sub(got, want)); d > 1e-9 {
			t.Errorf("%s %v, want %v", what, got, want)
		}
	}
	// 5 m ahead of it as it stood upright: 5 m along the way that ahead points now.
	c.seen(barrier, 100).Hull(Vec{10, 0, 5}, Vec{0, 0, 1}, 9)
	near("the ray starts at", from, Vec{10, -5, 0})
	near("the ray goes along", along, Vec{0, -1, 0})
	// A shot of the very tick it now stands at goes straight through.
	c.seen(barrier, 110).Hull(Vec{10, 0, 5}, Vec{0, 0, 1}, 9)
	near("at the present tick the ray starts at", from, Vec{10, 0, 5})
	// Half of the way: tilted by 45 degrees then, so 45 more to come.
	c.seen(barrier, 105).Hull(Vec{10, 0, 5}, Vec{0, 0, 1}, 9)
	s := 5 * math.Sqrt2 / 2
	near("half way the ray starts at", from, Vec{10, -s, s})
}

// The hit volumes of a body with a whole rotation stand under it: a capsule straight up from the feet, tilted a quarter turn about x, lies
// along +z, so a ray from the side crosses it there and passes where it stood upright.
func TestVolumesTurnWithTheWholeRotation(t *testing.T) {
	volume := []Volume{{A: Vec{0, 0, 0}, B: Vec{0, 2, 0}, Radius: 0.25}}
	upright := Target{Volumes: volume}
	tilted := Target{Volumes: volume, Turn: [4]float64{math.Sin(math.Pi / 4), 0, 0, math.Cos(math.Pi / 4)}}
	high, low := Vec{-5, 1, 0}, Vec{-5, 0, 1}
	across := Vec{1, 0, 0}
	if _, _, ok := upright.Trace(high, across, 9); !ok {
		t.Error("upright: a ray at 1 m up missed")
	}
	if _, _, ok := upright.Trace(low, across, 9); ok {
		t.Error("upright: a ray 1 m ahead met it")
	}
	if _, _, ok := tilted.Trace(high, across, 9); ok {
		t.Error("tilted: a ray at 1 m up met it")
	}
	if _, _, ok := tilted.Trace(low, across, 9); !ok {
		t.Error("tilted: a ray 1 m ahead missed")
	}
}

// A barrier whose holder turned since is met as its client drew it: the ray goes through the turn too, about the barrier's feet.
func TestAShotMeetsATurnedBarrierAsItsClientDrewIt(t *testing.T) {
	c := &Combat{history: map[uint32][]historyEntry{7: {{tick: 100, feet: Vec{10, 0, 0}, yaw: 0}, {tick: 110, feet: Vec{10, 0, 0}, yaw: math.Pi / 2}}}}
	var from, along Vec
	barrier := Target{Entity: 7, Feet: Vec{10, 0, 0}, Yaw: math.Pi / 2, Pet: true,
		Hull: func(origin, direction Vec, _ float64) (float64, bool) {
			from, along = origin, direction
			return 1, true
		},
	}
	c.seen(barrier, 100).Hull(Vec{10, 1, 5}, Vec{0, 0, 1}, 9) // 5 m along the way it faced then: 5 m along the way it faces now
	if d := math.Hypot(from[0]-15, from[2]); d > 1e-9 || from[1] != 1 {
		t.Errorf("the ray starts at %v, want {15 1 0}", from)
	}
	if d := math.Hypot(along[0]-1, along[2]); d > 1e-9 {
		t.Errorf("the ray goes along %v, want {1 0 0}", along)
	}
}
