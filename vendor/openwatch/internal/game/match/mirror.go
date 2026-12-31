// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "openwatch/internal/game/script/driver"

// mirrorKeep is how far back the bodies' velocities are kept for the mirror move mutator, in seconds. INFERRED: the client's
// movement state component (28) keeps its own history; the data's m_delay are
// variables the graphs set, and none of the mission graphs' values has been seen beyond a second.
const mirrorKeep = 3.0

// velocitySample is a body's velocity at a time of the match.
type velocitySample struct {
	at float64
	v  [3]float64
}

type velocityHistory struct {
	samples []velocitySample
	first   int
}

func (h velocityHistory) kept() []velocitySample {
	return h.samples[h.first:]
}

// trackVelocities keeps every player's and unit's body's velocity of this tick, for mirrorPush.
func (m *Match) trackVelocities() {
	if m.velocities == nil {
		m.velocities = map[uint32]velocityHistory{}
	}
	for _, p := range m.players {
		if p.gone || !p.hasBody || p.mover == nil {
			delete(m.velocities, p.body)
			continue
		}
		history := m.velocities[p.body]
		// Wait for enough expired samples to spread the cost of the copy over several ticks.
		if len(history.samples) == cap(history.samples) && history.first > len(history.samples)/4 {
			history.samples = history.samples[:copy(history.samples, history.kept())]
			history.first = 0
		}
		history.samples = append(history.samples, velocitySample{at: m.now, v: p.mover.Velocity})
		for history.first < len(history.samples) && history.samples[history.first].at < m.now-mirrorKeep {
			history.first++
		}
		m.velocities[p.body] = history
	}
}

// velocityAt is the entity's body's velocity at a time: the last kept at or before it, the first kept when the time is older
// than all; false for an entity none is kept of.
func (m *Match) velocityAt(entity uint32, at float64) ([3]float64, bool) {
	list := m.velocities[entity].kept()
	if len(list) == 0 {
		if p := m.playerByEntity(entity); p != nil && p.hasBody {
			list = m.velocities[p.body].kept()
		}
	}
	if len(list) == 0 {
		return [3]float64{}, false
	}
	for i := range list {
		if list[i].at > at {
			return list[max(0, i-1)].v, true
		}
	}
	return list[len(list)-1].v, true
}

// mirrorPush is the velocity STUStatescriptStateMoveMutatorMirrorTarget adds, as a share of the unit's speed: the update
// samples the target's movement state component (28) at the world's time less m_delay (vt+0x40) and,
// when it has a sample, writes m_scale times its velocity, in m/s (no factor of the unit's speed, unlike the other mutators),
// which a share divides by the unit's speed. INFERRED: the sample is the last velocity kept at or before that time
// (trackVelocities; the component's own sampling is not read). False when no state is on or the target has no velocity kept.
func (m *Match) mirrorPush(mirror driver.Mirror, speed float64) ([2]float64, bool) {
	if !mirror.On || mirror.Target == 0 || speed <= 0 {
		return [2]float64{}, false
	}
	v, ok := m.velocityAt(mirror.Target, m.now-float64(mirror.Delay))
	if !ok {
		return [2]float64{}, false
	}
	k := float64(mirror.Scale) / speed
	return [2]float64{v[0] * k, v[2] * k}, true
}
