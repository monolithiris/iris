// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/props"
)

// A pull whose destination names an entity (a MoveTo's m_destinationEntity: Seismic Slam's dive onto a moving deck, 0B27 n18)
// flies to where the entity has its point at each step, led by the entity's motion over its last tick
// , so it ends on the point where the deck has taken it; without the lead it ended a tick's slide short
// (glorp-doom's TestDoomfistsSlamOnAMovingDeckLandsWhereTheDeckTookItsPoint: 48 mm at 3 m/s).
func TestAPullFollowsTheEntityItsPointIsOn(t *testing.T) {
	t.Parallel()
	const deck, speed = 7, 3.0
	tick := 0
	m := testMover()
	m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
		if entity != deck {
			return [3]float64{}, props.Quat{}, false
		}
		at := tick
		if before {
			at--
		}
		return [3]float64{speed * 0.016 * float64(at), 0, 0}, props.Quat{0, 0, 0, 1}, true
	})
	local := [3]float64{0, 2, 6}
	dir, way := PullDirection(m.Position, local)
	key := [3]int{1, 2, 1}
	m.SetPull(&PullConfig{
		Destination: local, Direction: dir, Top: PullTop(10, 0, way), Accel: 100, Lateral: 0.3, Progress: 1, Stuck: 0.3,
		CapFlat: 10000, CapUp: 10000, CapTotal: 0, Entity: deck, Local: local,
	}, key)
	for frame := 1; frame <= 60; frame++ {
		tick = frame // the deck moves in the tick, before the step
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Subframe: commands.NoSubframe}, 0.016, frame)
		if m.PullStatus(key) != PullArrived {
			continue
		}
		want := [3]float64{speed*0.016*float64(tick) + local[0], local[1], local[2]}
		if math.Abs(m.Position[0]-want[0]) > 1e-3 || math.Abs(m.Position[1]-want[1]) > 1e-3 || math.Abs(m.Position[2]-want[2]) > 1e-3 {
			t.Fatalf("arrived in tick %d at %v, want the point where the deck has it, %v", frame, m.Position, want)
		}
		return
	}
	t.Fatalf("no arrival in 60 ticks: the body at %v", m.Position)
}

// A MoveTo with m_ignoreBackwardsVelocity (Chain Hook's victim pull, 01C9 n0) leads its destination by the entity's motion less
// the backward part in the entity's frame: the sideways part stays, and so does a backward world motion that
// is forward for an entity turned round.
func TestAPullThatIgnoresBackwardsVelocityDropsOnlyTheBackwardLead(t *testing.T) {
	t.Parallel()
	const hog = 7
	for _, c := range []struct {
		rotation props.Quat
		ignore   bool
		want     [3]float64
	}{
		{props.Quat{0, 0, 0, 1}, false, [3]float64{0.05, 1, 2 - 0.08}},
		{props.Quat{0, 0, 0, 1}, true, [3]float64{0.05, 1, 2}},
		{props.Quat{0, 1, 0, 0}, true, [3]float64{0.05, 1, -2 - 0.08}}, // turned round: -z is his forward
	} {
		m := testMover()
		m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
			if before {
				return [3]float64{-0.05, 0, 0.08}, c.rotation, true
			}
			return [3]float64{}, c.rotation, true
		})
		h := pullEntry{cfg: PullConfig{Entity: hog, Local: [3]float64{0, 1, 2}, IgnoreBackwards: c.ignore}}
		m.pullFollow(&h)
		for k := range c.want {
			if math.Abs(h.cfg.Destination[k]-c.want[k]) > 1e-5 {
				t.Fatalf("rotation %v ignore %v: destination %v, want %v", c.rotation, c.ignore, h.cfg.Destination, c.want)
			}
		}
	}
}
