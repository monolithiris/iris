// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/roles"
)

// A held MoveTo flight to a fixed point on a map object's top, under StopOnLostGround, stops when the object goes from under the
// point only when the object was a breakable prop (it broke). Catches: the stop taking every flight whose ground went, so a
// Graviton Surge, a grapple or a Swift Strike to a point on the payload cart that rolled on, or on an ice wall's piece that
// expired, aborted on the server while the client's flight flew on.
func TestAFlightStopsForLostGroundOnlyWhenABreakablePropBroke(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		prop  bool
		moved bool // the object moves away (the cart rolls on), else it goes (a made entity expires, a prop breaks)
		stops bool
	}{
		{"CartRollsAway", false, true, false},
		{"MadeEntityExpires", false, false, false},
		{"PropBreaks", true, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := flightOverGoneGround(t, c.prop, c.moved); got != c.stops {
				t.Fatalf("the flight stopped: %v, want %v", got, c.stops)
			}
		})
	}
}

// flightOverGoneGround flies a body to the top of a slab 3 m over the floor, takes the slab away (moved: 20 m along x) 5 ticks
// in, and reports whether the flight stopped (PullStopped) before it arrived.
func flightOverGoneGround(t *testing.T, prop, moved bool) bool {
	const top = 3.0
	slab := func(x float64) *contacts.StaticShape {
		x0, x1 := x-2, x+2
		s := contacts.NewObstacleShape(collision.SoupMesh([]collision.Triangle9{
			{x0, top, 4, x0, top, 8, x1, top, 8},
			{x0, top, 4, x1, top, 8, x1, top, 4},
		}, []uint16{collision.Kept, collision.Kept}, []uint16{0, 0}), nil, 0)
		s.Prop = prop
		return s
	}
	here, away := slab(0), slab(20)
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{}, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
	gone := false
	m.SetObjects(func(at [3]float64, reach float64) []contacts.Obstacle {
		s := here
		if gone {
			if !moved {
				return nil
			}
			s = away
		}
		if float64(s.FatLow[0])-reach > at[0] || at[0] > float64(s.FatHigh[0])+reach || 4-reach > at[2] || at[2] > 8+reach || top-reach > at[1] || at[1] > top+reach {
			return nil
		}
		return []contacts.Obstacle{{Shape: s}}
	})
	m.StopOnLostGround = true
	dest := [3]float64{0, top, 6}
	dir, way := PullDirection(m.Position, dest)
	key := [3]int{1, 2, 1}
	m.SetPull(&PullConfig{
		Destination: dest, Direction: dir, Top: PullTop(10, 0, way), Accel: 100, Lateral: 0.3, Progress: 1, Stuck: 0.3,
		CapFlat: 10000, CapUp: 10000,
	}, key)
	for frame := 1; frame <= 90; frame++ {
		gone = frame > 5
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Subframe: commands.NoSubframe}, 0.016, frame)
		switch m.PullStatus(key) {
		case PullStopped:
			return true
		case PullArrived:
			return false
		}
	}
	t.Fatalf("neither stopped nor arrived in 90 ticks: the body at %v, status %d", m.Position, m.PullStatus(key))
	return false
}
