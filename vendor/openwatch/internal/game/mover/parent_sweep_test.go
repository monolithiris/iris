// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/roles"
)

// belt is a carrying top (entity 77) a hair over the floor at y = 0, everywhere the floor is: a conveyor whose frame moves +x.
type belt struct{}

const beltTop = 0.002

func (belt) Ray(origin, direction [3]float64, length float64, category int) (float64, collision.TriInfo, bool) {
	if direction != [3]float64{0, -1, 0} || math.Abs(origin[0]) > 40 || math.Abs(origin[2]) > 40 || origin[1] < beltTop || origin[1]-beltTop > length {
		return 0, collision.TriInfo{}, false
	}
	a, b, c := [3]float64{origin[0] - 1, beltTop, origin[2] - 1}, [3]float64{origin[0] + 1, beltTop, origin[2] - 1}, [3]float64{origin[0], beltTop, origin[2] + 1}
	return origin[1] - beltTop, collision.TriInfo{A: a, B: b, C: c, Owner: 77, Part: 0}, true
}

// beltWorld is a floor at y = 0 with the belt on it, and a wall at x = wall (none when wall is 0).
func beltWorld(wall float64) *collision.World {
	const s = 40.0
	tris := []collision.Triangle9{{-s, 0, -s, -s, 0, s, s, 0, s}, {-s, 0, -s, s, 0, s, s, 0, -s}}
	if wall != 0 {
		tris = append(tris, collision.Triangle9{wall, -1, -s, wall, 6, s, wall, 6, -s}, collision.Triangle9{wall, -1, -s, wall, -1, s, wall, 6, s})
	}
	return collision.NewWorld(tris, nil, nil, "belt", nil).WithOverlay(belt{})
}

// rideBelt stands a body on the belt at x and gives it and a step that moves the belt's frame speed m/s along +x and runs one tick.
func rideBelt(t *testing.T, world *collision.World, x, speed float64) (*Mover, func(buttons int)) {
	t.Helper()
	const tick = 0.016
	at := 0.0
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{x, 0.5, 0}, 16384, world, DefaultData(), collision.Mover) // facing +x
	m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
		if before {
			return [3]float64{at - speed*tick, 0, 0}, props.Quat{0, 0, 0, 1}, entity == 77
		}
		return [3]float64{at, 0, 0}, props.Quat{0, 0, 0, 1}, entity == 77
	})
	frame := 0
	moving := false
	step := func(buttons int) {
		if moving {
			at += speed * tick
		}
		frame++
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Buttons: buttons, Subframe: commands.NoSubframe, Yaw: 16384}, tick, frame)
	}
	for i := 0; i < 40; i++ { // still belt: the body lands on it and is parented
		step(0)
	}
	if m.Parent() != 77 {
		t.Fatalf("the body did not come onto the belt: parent %d at %v", m.Parent(), m.Position)
	}
	moving = true
	return m, step
}

// A body carried into a wall stops at it: the client adds the parent's motion to the body's own
// displacement and the character move sweeps the sum once, so the wall holds the capsule. A server that
// put the body where the parent's frame held it, with no sweep, carried it through the wall.
func TestACarriedBodyStopsAtAWallItsParentCarriesItInto(t *testing.T) {
	t.Parallel()
	m, step := rideBelt(t, beltWorld(12), 10, 50) // a fast carrier: a tick's carry (0.8 m) is more than the capsule's radius
	for i := 0; i < 30; i++ {                     // 24 m unobstructed, the wall is 2 m away
		step(0)
	}
	radius, _ := m.capsule(false)
	if m.Position[0] > 12-radius+0.02 {
		t.Fatalf("the body carried into the wall at x 12 stands at x %.3f, want at most %.3f (the wall less its radius)", m.Position[0], 12-radius)
	}
	if m.Position[0] < 12-radius-0.1 {
		t.Fatalf("the body stands at x %.3f, short of the wall (%.3f): the carry did not take it there", m.Position[0], 12-radius)
	}
}

// A blink from a carrier is not carried in its tick: the blink's own move runs with the zero vector for the
// ground's motion, and the body was not put where the parent took it first (the
// carry only enters the move), so the search starts from the uncarried place. A server that teleported the body by the carrier's
// motion before the tick blinked from a place one tick of the carrier further on.
func TestABlinkFromACarrierIsNotCarriedInItsTick(t *testing.T) {
	t.Parallel()
	const speed = 3.0
	m, step := rideBelt(t, beltWorld(0), 0, speed)
	for i := 0; i < 10; i++ { // riding
		step(0)
	}
	b := Blink{Distance: 7.5, Fallback: 1, DeadZone: 0.1, LiftGround: 1, DropGround: 1.5, LiftAir: 1, DropAir: 1}
	before := m.Position
	m.Dash(b)
	step(0)
	moved := m.Position[0] - before[0]
	if math.Abs(moved-b.Distance) > 0.01 {
		t.Fatalf("the blink from the belt moved the body %.4f m in x (to %v from %v), want the blink's %.2f (no carry in its tick; the carrier's tick is %.3f)",
			moved, m.Position, before, b.Distance, speed*0.016)
	}
}
