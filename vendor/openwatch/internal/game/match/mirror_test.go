// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
)

// The mirror move mutator as the update computes it (cases derived by hand from the listing): m_scale times the target's
// velocity m_delay seconds ago, in m/s, here as a share of the unit's speed; nothing with no state, no target or no velocity
// kept of it.
func TestTheMirrorMutatorCopiesItsTargetsVelocityOfTheDelayAgo(t *testing.T) {
	m := &Match{now: 10, velocities: map[uint32]velocityHistory{
		7: {samples: []velocitySample{{at: 9.4, v: [3]float64{1, 0, 0}}, {at: 9.6, v: [3]float64{0, 0, 3}}, {at: 10, v: [3]float64{-2, 0, 0}}}},
	}}
	got, ok := m.mirrorPush(driver.Mirror{On: true, Target: 7, Scale: -1, Delay: 0.5}, 6)
	if !ok || got != ([2]float64{-1.0 / 6, 0}) {
		t.Fatalf("the push is %v (%v), want -1 x (1, 0, 0) of 0.5 s ago over the speed 6", got, ok)
	}
	if got, _ := m.mirrorPush(driver.Mirror{On: true, Target: 7, Scale: 2, Delay: 0.3}, 6); got != ([2]float64{0, 1}) {
		t.Fatalf("the push 0.3 s back is %v, want 2 x (0, 0, 3) over 6", got)
	}
	for _, mirror := range []driver.Mirror{{Target: 7, Scale: 1}, {On: true, Scale: 1}, {On: true, Target: 8, Scale: 1}} {
		if _, ok := m.mirrorPush(mirror, 6); ok {
			t.Errorf("%+v pushed", mirror)
		}
	}
}

func TestVelocityHistoryKeepsReassignedBodies(t *testing.T) {
	const (
		entity   = 0x100
		body     = entity | 1
		nextBody = entity | 2
		lastTick = 1024
		tickRate = 64
	)
	p := &Player{entity: entity, body: body, hasBody: true, mover: &mover.Mover{}}
	m := &Match{players: []*Player{p}}
	record := func(tick int) {
		m.now = float64(tick) / tickRate
		p.mover.Velocity = [3]float64{float64(tick)}
		m.trackVelocities()
	}
	check := func(id uint32, tick, wantTick int) {
		t.Helper()
		want := [3]float64{float64(wantTick)}
		if got, ok := m.velocityAt(id, float64(tick)/tickRate); !ok || got != want {
			t.Fatalf("velocity for %x at tick %d = %v (%t), want %v", id, tick, got, ok, want)
		}
	}

	for tick := 0; tick <= lastTick; tick++ {
		record(tick)
	}
	check(body, 0, lastTick-3*tickRate)
	check(entity, lastTick-120, lastTick-120)

	p.body = nextBody
	record(lastTick + 1)
	check(entity, lastTick-120, lastTick+1)
	record(lastTick + 280)
	check(body, 0, lastTick-3*tickRate)
	check(body, lastTick+280, lastTick)

	p.body = body
	record(lastTick - tickRate)
	check(entity, lastTick-120, lastTick-120)
	check(body, lastTick, lastTick-tickRate)
	check(nextBody, lastTick+280, lastTick+280)
}
