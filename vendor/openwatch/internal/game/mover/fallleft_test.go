// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/roles"
)

// FallFramesLeft foresees the tick whose step lands a thrown body (the landing window's fall, driver fallArrival) and leaves the
// mover as it was: stepping on finds the ground at that tick.
func TestFallFramesLeftIsTheTickTheFallLands(t *testing.T) {
	t.Parallel()
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{0, 3, 0}, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
	m.Velocity = [3]float64{6, 4, 2}
	// a map object far off, asked for again where the body is: the look-ahead's fall goes past the reach of the tick's ask
	m.SetObjects(func(at [3]float64, reach float64) []contacts.Obstacle {
		x := contacts.V3{float32(at[0]) + 30, float32(at[1]), float32(at[2])}
		return []contacts.Obstacle{{A: x, B: contacts.V3{x[0], x[1] + 1, x[2]}, Radius: 0.3, Mask: 0xFFFF}}
	})
	step := func(frame int) {
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Subframe: commands.NoSubframe}, 0.016, frame)
	}
	step(1)
	if !m.Airborne() {
		t.Fatal("the thrown body did not leave the ground")
	}
	if _, ok := m.FallFramesLeft(3); ok {
		t.Fatal("a landing past the look-ahead was foreseen")
	}
	pos, vel, air, flags := m.Position, m.Velocity, m.AirTicks, m.flags
	body, near, nearAt := m.body, m.near, m.nearAt
	if body == nil || len(near) == 0 {
		t.Fatal("the body met no map object")
	}
	left, ok := m.FallFramesLeft(200)
	if !ok {
		t.Fatal("no landing foreseen")
	}
	if m.Position != pos || m.Velocity != vel || m.AirTicks != air || m.flags != flags || m.last.Frame != 1 {
		t.Fatalf("the look-ahead moved the mover: %v %v %d %#x, was %v %v %d %#x", m.Position, m.Velocity, m.AirTicks, m.flags, pos, vel, air, flags)
	}
	if m.body != body || m.nearAt != nearAt || len(m.near) != len(near) || m.near[0] != near[0] {
		t.Fatalf("the look-ahead left its map objects: %v at %v, was %v at %v", m.near, m.nearAt, near, nearAt)
	}
	for n := 1; n <= 200; n++ {
		step(1 + n)
		if !m.Airborne() {
			if n != left {
				t.Fatalf("landed %d ticks on, foreseen %d", n, left)
			}
			if _, ok := m.FallFramesLeft(200); ok {
				t.Fatal("a standing body has a landing foreseen")
			}
			return
		}
	}
	t.Fatal("never landed")
}

// FallFramesIn gives a landing on the same side of sure as FallFramesLeft's (within most, or none) and leaves the mover as it was,
// over a floor with a step up beside it, where held keys land sooner or later than let go, and look-aheads on both sides of each landing.
func TestFallFramesInIsOnTheSideOfSureFallFramesLeftIs(t *testing.T) {
	t.Parallel()
	const size = 50.0
	world := collision.NewWorld([]collision.Triangle9{
		{-size, 0, -size, -size, 0, size, size, 0, size}, {-size, 0, -size, size, 0, size, size, 0, -size},
		{3, 1.5, -size, 3, 1.5, size, size, 1.5, size}, {3, 1.5, -size, size, 1.5, size, size, 1.5, -size},
	}, nil, nil, "step", nil)
	side := func(left int, ok bool, most, sure int) int {
		switch {
		case ok && left <= sure:
			return 0
		case ok && left <= most:
			return 1
		}
		return 2
	}
	var sides [3]int
	sooner := [2]int{} // setups whose keys-let-go peek lands sooner, later
	for _, keys := range []commands.Command{{Extra: 60}, {Forward: 127, Extra: 60}, {Forward: -127, Extra: 60}, {Right: 127, Extra: 60}} {
		for up := 0.0; up <= 6; up += 1 {
			for vx := -2.0; vx <= 6; vx += 2 {
				ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
				m := ms.New([3]float64{0, 3, 0}, 0, world, DefaultData(), collision.Team0)
				m.Velocity = [3]float64{vx, up, vx}
				keys.Frame, keys.Follows = 1, 0
				m.Step(keys, 0.016, 1)
				if !m.Airborne() {
					continue
				}
				free := commands.Command{Frame: keys.Frame, Yaw: keys.Yaw, Pitch: keys.Pitch, Subframe: commands.NoSubframe}
				a, _, _ := m.fallPeek(keys, 200)
				b, _, _ := m.fallPeek(free, 200)
				switch {
				case b < a:
					sooner[0]++
				case b > a:
					sooner[1]++
				}
				for _, most := range []int{min(a, b) - 1, min(a, b), max(a, b), 60} {
					for _, sure := range []int{0, min(a, b) - 1, min(a, b), max(a, b) - 1, max(a, b), most} {
						if most < 1 || sure < 0 || sure > most {
							continue
						}
						left, ok := m.FallFramesLeft(most)
						pos, vel, air, flags := m.Position, m.Velocity, m.AirTicks, m.flags
						in, inOK := m.FallFramesIn(most, sure)
						if m.Position != pos || m.Velocity != vel || m.AirTicks != air || m.flags != flags {
							t.Fatal("FallFramesIn moved the mover")
						}
						want := side(left, ok, most, sure)
						if got := side(in, inOK, most, sure); got != want {
							t.Fatalf("%+v up %.0f vx %.0f most %d sure %d: FallFramesIn %d %v, FallFramesLeft %d %v", keys, up, vx, most, sure, in, inOK, left, ok)
						}
						sides[want]++
					}
				}
			}
		}
	}
	if sides[0] == 0 || sides[1] == 0 || sides[2] == 0 || sooner[0] == 0 || sooner[1] == 0 {
		t.Fatalf("a case was never met: sides %v, keys let go sooner and later %v", sides, sooner)
	}
}

// FallFramesLeft gives the sooner landing of the two peeks, also where it leaves the keys-let-go peek out (no throttle, jump or
// crouch held, no step delay read).
func TestFallFramesLeftIsTheSoonerOfBothPeeks(t *testing.T) {
	t.Parallel()
	for _, keys := range []commands.Command{
		{Extra: 60, Subframe: 40},             // idle: the second peek is left out
		{Forward: 127, Right: -60, Extra: 60}, // held keys: both run
		{Buttons: commands.Crouch, Extra: 60}, // crouch held: both run
	} {
		ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
		m := ms.New([3]float64{0, 3, 0}, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
		m.Velocity = [3]float64{6, 4, 2}
		keys.Frame, keys.Follows = 1, 0
		m.Step(keys, 0.016, 1)
		if !m.Airborne() {
			t.Fatal("the thrown body did not leave the ground")
		}
		free := commands.Command{Frame: keys.Frame, Yaw: keys.Yaw, Pitch: keys.Pitch, Subframe: commands.NoSubframe}
		a, aok, _ := m.fallPeek(keys, 200)
		b, bok, _ := m.fallPeek(free, 200)
		if !aok || !bok {
			t.Fatalf("%+v: a peek found no landing", keys)
		}
		left, ok := m.FallFramesLeft(200)
		if !ok || left != min(a, b) {
			t.Fatalf("%+v: foreseen %d %v, the peeks %d and %d", keys, left, ok, a, b)
		}
	}
}

// A mover whose world says its rays only read (SetPureWorld) leaves the after-move probe's disc out when the step probed, and
// steps a walk off a ledge, the fall and the landing as a mover without that word does, tick by tick.
func TestAPureWorldLeavesOutOnlyTheUnusedDisc(t *testing.T) {
	t.Parallel()
	world := collision.NewWorld([]collision.Triangle9{
		{-50, 0, -50, -50, 0, 50, 50, 0, 50}, {-50, 0, -50, 50, 0, 50, 50, 0, -50},
		{-1, 2, -1, -1, 2, 1, 1, 2, 1}, {-1, 2, -1, 1, 2, 1, 1, 2, -1},
	}, nil, nil, "ledge", nil)
	asked := 0
	movers := [2]*Mover{}
	for i := range movers {
		ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
		movers[i] = ms.New([3]float64{0, 2, 0}, 0, world, DefaultData(), collision.Team0)
		movers[i].SetCarrier(func(uint32, uint32, bool) ([3]float64, props.Quat, bool) { return [3]float64{}, props.Quat{}, false })
	}
	movers[1].SetPureWorld(func() bool { asked++; return true })
	for frame := 1; frame <= 120; frame++ {
		c := commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Forward: 127, Yaw: 0, Subframe: commands.NoSubframe}
		for _, m := range movers {
			m.Step(c, 0.016, frame)
		}
		a, b := movers[0], movers[1]
		ga, oka := a.Underfoot()
		gb, okb := b.Underfoot()
		if a.Position != b.Position || a.Velocity != b.Velocity || a.flags != b.flags || ga != gb || oka != okb {
			t.Fatalf("frame %d: %v %v %#x %v, with the word %v %v %#x %v", frame, a.Position, a.Velocity, a.flags, ga, b.Position,
				b.Velocity, b.flags, gb)
		}
	}
	if asked == 0 {
		t.Fatal("no probe left its disc out: the fall was never stepped")
	}
}

// A look-ahead in a pure world asks for the map's objects again only where its fall leaves the room of the last ask, and lands on
// the tick a look-ahead that asks at every step does: on a slab and beside a character, falling slowly and fast.
func TestAPureWorldsLookAheadLandsOnObjectsItAskedForOnce(t *testing.T) {
	t.Parallel()
	slab := contacts.NewObstacleShape(collision.SoupMesh([]collision.Triangle9{
		{-20, 1, -20, -20, 1, 20, 20, 1, 20}, {-20, 1, -20, 20, 1, 20, 20, 1, -20},
	}, []uint16{0xFFFF, 0xFFFF}, []uint16{0, 0}), nil, 0)
	for _, down := range []float64{0, -30, -90} {
		asks, left := [2]int{}, [2]int{}
		for i := range asks {
			ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
			m := ms.New([3]float64{0, 18, 0}, 0, collision.FlatWorld(-50, 50), DefaultData(), collision.Team0)
			m.SetCarrier(func(uint32, uint32, bool) ([3]float64, props.Quat, bool) { return [3]float64{}, props.Quat{}, false })
			m.SetObjects(func(at [3]float64, reach float64) []contacts.Obstacle {
				asks[i]++
				if at[1]-reach > 1 { // the slab's height, as Match.solidsFor leaves out what is past the reach
					return nil
				}
				return []contacts.Obstacle{{Shape: slab}}
			})
			m.SetObstacles([]contacts.Obstacle{{A: contacts.V3{0.4, 8, 0}, B: contacts.V3{0.4, 9, 0}, Radius: 0.3, Mask: 0xFFFF, Entity: 7}})
			if i == 1 {
				m.SetPureWorld(func() bool { return true })
			}
			m.Step(commands.Command{Frame: 1, Subframe: commands.NoSubframe}, 0.016, 1)
			m.Velocity[1] = down
			asks[i] = 0
			var ok bool
			if left[i], ok = m.FallFramesLeft(200); !ok {
				t.Fatalf("down %v: no landing foreseen", down)
			}
			if m.peek != (peekSteps{}) {
				t.Fatalf("the look-ahead left its state on the mover: %+v", m.peek)
			}
			m.peek.pure = true
			first, again := m.peekMeets(), m.peekMeets()
			m.Position[0] += objectsNear
			if past := m.peekMeets(); first || !again || past {
				t.Fatalf("a look-ahead's step has its obstacles: the first %v, the next %v, one past the ask's room %v", first, again, past)
			}
		}
		if left[0] != left[1] {
			t.Errorf("down %v: a pure world's look-ahead lands %d ticks on, one that asks at every step %d", down, left[1], left[0])
		}
		if asks[1] >= asks[0] {
			t.Errorf("down %v: a pure world's look-ahead asked %d times, one that asks at every step %d", down, asks[1], asks[0])
		}
	}
}

func BenchmarkFallFramesLeft(b *testing.B) {
	for _, tc := range []struct {
		name    string
		forward int
	}{
		{name: "Released"},
		{name: "Held", forward: 127},
	} {
		b.Run(tc.name, func(b *testing.B) {
			ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
			m := ms.New([3]float64{0, 3, 0}, 0, collision.FlatWorld(0, 50), DefaultData(), collision.Team0)
			m.Velocity = [3]float64{6, 4, 2}
			m.Step(commands.Command{Frame: 1, Forward: tc.forward, Subframe: commands.NoSubframe}, 0.016, 1)
			if !m.Falling() {
				b.Fatal("the body did not start falling")
			}
			b.ReportAllocs()
			for b.Loop() {
				m.FallFramesLeft(8)
			}
		})
	}
}
