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

// slab is a flat object top at y = 3 over x in [at-2, at+2], z in [-2, 2] that carries (entity 77).
type slab struct{ at *float64 }

func (s slab) Ray(origin, direction [3]float64, length float64, category int) (float64, collision.TriInfo, bool) {
	if direction != [3]float64{0, -1, 0} || math.Abs(origin[0]-*s.at) > 2 || math.Abs(origin[2]) > 2 || origin[1] < 3 || origin[1]-3 > length {
		return 0, collision.TriInfo{}, false
	}
	a, b, c := [3]float64{*s.at - 2, 3, -2}, [3]float64{*s.at + 2, 3, -2}, [3]float64{*s.at, 3, 2}
	return origin[1] - 3, collision.TriInfo{A: a, B: b, C: c, Owner: 77, Part: 2}, true
}

// A body that comes onto a carrier moving sideways takes the carrier's velocity off its own (it is then in the carrier's frame), and one
// that jumps off it adds the carrier's velocity back: the client's change of parent (: out of the old frame with the parent's
// velocity added, into the new one with the new parent's taken off) with the owner's state in the world-frame flag.
// A server that kept the world velocity as the velocity in the frame moved the body by the carrier's speed more than the client while
// it was parented. The change runs ahead of the step's ground phase and move (relinkVelocity), so the step that boards works its
// ground friction on the velocity in the frame already: the body lands as one landing on still ground at the slab's speed backwards.
func TestABodyBoardsAMovingCarrierAtItsSpeedRelativeToItAndLeavesItWithTheCarriersSpeed(t *testing.T) {
	t.Parallel()
	const speed, tick = 3.0, 0.016 // the slab goes +x at 3 m/s
	landed := func() float64 {     // the velocity after the landing step of a body that falls onto the still slab at -speed in x
		at := 10.0
		m := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()}).New([3]float64{10, 4, 0}, 0,
			collision.FlatWorld(1, 200).WithOverlay(slab{&at}), DefaultData(), collision.Mover)
		m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
			return [3]float64{at, 0, 0}, props.Quat{0, 0, 0, 1}, entity == 77
		})
		for frame := 1; frame < 60; frame++ {
			m.Velocity[0] = -speed
			m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Subframe: commands.NoSubframe}, tick, frame)
			if m.Parent() == 77 {
				return m.Velocity[0]
			}
		}
		t.Fatal("the body never came onto the still slab")
		return 0
	}()
	if landed < -speed+0.5 {
		t.Fatalf("the landing step left %.3f m/s of %.1f: no ground friction to compare with", landed, -speed)
	}
	at := 10.0
	world := collision.FlatWorld(1, 200).WithOverlay(slab{&at})
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{10, 4, 0}, 0, world, DefaultData(), collision.Mover)
	m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
		if before {
			return [3]float64{at - speed*tick, 0, 0}, props.Quat{0, 0, 0, 1}, entity == 77
		}
		return [3]float64{at, 0, 0}, props.Quat{0, 0, 0, 1}, entity == 77
	})
	frame := 0
	step := func(buttons int) {
		at += speed * tick
		frame++
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Buttons: buttons, Subframe: commands.NoSubframe}, tick, frame)
	}
	boarded := false
	for i := 0; i < 60 && !boarded; i++ {
		step(0)
		if m.Parent() == 77 {
			boarded = true
			// it fell straight down: in the slab's frame it goes back at the slab's speed, less the landing step's friction
			if math.Abs(m.Velocity[0]-landed) > 0.01 {
				t.Errorf("the body boarded the slab at %.3f m/s in x in its frame, want %.3f (its world 0 less the slab's %.1f, as a "+
					"landing at %.1f leaves it)", m.Velocity[0], landed, speed, -speed)
			}
		}
	}
	if !boarded {
		t.Fatal("the body never came onto the slab")
	}
	for i := 0; i < 60; i++ { // stand on it until the ground stops the body in the frame
		step(0)
	}
	if m.Parent() != 77 || math.Abs(m.Velocity[0]) > 0.05 {
		t.Fatalf("standing on the slab: parent %d, velocity in its frame %v, want 77 and still", m.Parent(), m.Velocity)
	}
	for i := 0; i < 30; i++ {
		buttons := 0
		if i < 3 {
			buttons = commands.Jump
		}
		step(buttons)
		if m.Parent() == 0 {
			if math.Abs(m.Velocity[0]-speed) > 0.05 {
				t.Errorf("the body left the slab at %.3f m/s in x, want the slab's %.1f", m.Velocity[0], speed)
			}
			return
		}
	}
	t.Fatal("the body never left the slab after a jump")
}

// The client's parent velocity does not hold the motion of the node under the body, only that of the carrier's root (CLIENT run
// 20261103-025316-l_side2: stepping off Ice Wall's column, a made entity whose root stands and whose bone rises at 23 m/s, it goes on at
// about nothing): a body boards and leaves such a node without its speed, and a moving root's speed it keeps.
func TestABodyKeepsTheSpeedOfTheCarriersRootButNotOfTheNodeUnderIt(t *testing.T) {
	t.Parallel()
	const speed, tick = 3.0, 0.016
	for _, rootMoves := range []bool{false, true} {
		at := 10.0
		world := collision.FlatWorld(1, 200).WithOverlay(slab{&at})
		ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
		m := ms.New([3]float64{10, 4, 0}, 0, world, DefaultData(), collision.Mover)
		m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
			place := at
			if before {
				place -= speed * tick
			}
			if node == 0 && !rootMoves {
				place = 10
			}
			return [3]float64{place, 0, 0}, props.Quat{0, 0, 0, 1}, entity == 77
		})
		frame := 0
		step := func(buttons int) {
			at += speed * tick
			frame++
			m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Buttons: buttons, Subframe: commands.NoSubframe}, tick, frame)
		}
		for i := 0; i < 90; i++ {
			step(0)
		}
		if m.Parent() != 77 {
			t.Fatalf("root moves %v: the body is not on the slab", rootMoves)
		}
		want := 0.0
		if rootMoves {
			want = speed
		}
		left := false
		for i := 0; i < 30 && !left; i++ {
			buttons := 0
			if i < 3 {
				buttons = commands.Jump
			}
			step(buttons)
			if m.Parent() == 0 {
				left = true
				if math.Abs(m.Velocity[0]-want) > 0.05 {
					t.Errorf("root moves %v: the body left at %.3f m/s in x, want %.1f", rootMoves, m.Velocity[0], want)
				}
			}
		}
		if !left {
			t.Fatalf("root moves %v: the body never left the slab", rootMoves)
		}
	}
}

// The parent velocity is the carrier's times its STUMovingPlatform m_inheritSurfaceVelocityFactor. A body that jumps off
// Volskaya's conveyor (0.15) goes on at 0.15 of its speed, off a spawn door (0) at none of it.
func TestABodyTakesOverTheCarriersShareOfItsSpeed(t *testing.T) {
	t.Parallel()
	const speed, tick = 3.0, 0.016
	for _, share := range []float64{1, 0.15, 0} {
		at := 10.0
		m := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()}).New([3]float64{10, 4, 0}, 0,
			collision.FlatWorld(1, 200).WithOverlay(slab{&at}), DefaultData(), collision.Mover)
		m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
			if before {
				return [3]float64{at - speed*tick, 0, 0}, props.Quat{0, 0, 0, 1}, entity == 77
			}
			return [3]float64{at, 0, 0}, props.Quat{0, 0, 0, 1}, entity == 77
		})
		m.SetInherit(func(uint32) float64 { return share })
		rode, left := false, false
		for frame := 1; frame < 200 && !left; frame++ {
			at += speed * tick
			buttons := 0
			if frame > 120 {
				buttons = commands.Jump
			}
			m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Buttons: buttons, Subframe: commands.NoSubframe}, tick, frame)
			rode = rode || m.Parent() == 77
			left = rode && m.Parent() == 0
		}
		if !left {
			t.Fatalf("share %.2f: the body rode the slab: %v, and never left it", share, rode)
		}
		if math.Abs(m.Velocity[0]-share*speed) > 0.05 {
			t.Errorf("share %.2f: the body left the slab at %.3f m/s, want %.3f", share, m.Velocity[0], share*speed)
		}
	}
}
