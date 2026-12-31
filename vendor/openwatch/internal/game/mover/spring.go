// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/collision"
)

// springStep runs the pogo spring in float32 as the client (dt too): the offsets end up in the movement state as
// u16 steps.
func (m *Mover) springStep(dt float64, ground *collision.Ground, start [3]float64) {
	d := m.base
	if ground != nil {
		m.Position[1] = ground.Y // the feet stand on the ground
	}
	y0, pogo0, spring0 := start[0], start[1], start[2] // the tick start's feet and pogo vector
	rest := f32(f32(y0+f32(pogo0+spring0)) - f32(m.Position[1]))
	offset := f32(rest - m.pogoNow())
	second := m.spring2
	var spring, speed float64
	if math.Abs(offset) > m.r.springRest {
		omega := f32(d.PogoFrequency * float64(twoPi))
		h := f32(omega * dt)
		pull := f32(f32(f32(omega*omega)*dt) * offset)
		damping := f32(f32(f32(f32(d.PogoDamping+d.PogoDamping)+h)*h) + 1.0)
		speed = f32(f32(m.springSpeed-pull) / damping)
		spring = f32(f32(speed*dt) + offset)
		moved := math.Abs(f32(spring - m.spring))
		if math.Abs(spring) <= m.r.springRest {
			spring = 0
			if dt > tinyF {
				speed = -f32(offset / dt)
			} else {
				speed = 0
			}
		}
		// The second offset wears off by as much as the first moved.
		if second != 0 {
			switch {
			case moved > math.Abs(second):
				second = 0
			case second > 0:
				second = f32(second - moved)
			default:
				second = f32(second + moved)
			}
		}
	} else {
		spring, second, speed = 0, 0, 0
	}
	m.spring = math.Min(math.Max(spring, m.springLow), m.springHigh)
	m.spring2 = math.Min(math.Max(second, m.springLow), m.springHigh)
	m.springGrid()
	m.springSpeed = quantise(speed)
}

// springGrid sets both offsets as the client stores them: u16 steps of 1/32768 of their range, and the offsets
// back from those.
func (m *Mover) springGrid() {
	low := m.springLow
	span := f32(m.springHigh - low)
	if span <= tinyF {
		m.spring, m.spring2 = 0, 0
		m.springSteps = [2]int{}
		return
	}
	inverse := f32(1.0 / span)
	var steps [2]int
	for k, value := range [2]float64{m.spring, m.spring2} {
		fraction := min(1.0, max(0.0, f32(f32(value-low)*inverse)))
		steps[k] = int(math.Floor(f32(fraction*springSteps+0.5))) & 0xFFFF
	}
	m.springSteps = steps
	offsets := m.SpringOffsets(steps)
	m.spring, m.spring2 = offsets[0], offsets[1]
}

// SpringOffsets are the offsets, in metres, that two spring steps of a record stand for in this mover's range, as the client
// reads them back: 0 steps are the bottom of the range; a range too short to hold steps reads 0.
func (m *Mover) SpringOffsets(steps [2]int) [2]float64 {
	low := m.springLow
	span := f32(m.springHigh - low)
	if span <= tinyF {
		return [2]float64{}
	}
	return [2]float64{f32(f32(span*(float64(steps[0])/springSteps)) + low), f32(f32(span*(float64(steps[1])/springSteps)) + low)}
}
