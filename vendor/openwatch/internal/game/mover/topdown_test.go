// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"
)

// Doomfist's Meteor Strike (0xC51 n70, STUStatescriptStateMoveAsColumn) hangs class 13 on the mover: its phase 1 returns 1, so the
// tick runs no probe and no transitions and the air ticks (state +0x10) hold. The live 2026-10-30 Nepal session had the
// server's air ticks one above the client's for ~80 frames in 4 Meteor Strike episodes (319 desync rows): the server counted
// them. Control: the same airborne body without the class counts one a tick.
func TestTopDownViewHoldsTheAirTicks(t *testing.T) {
	t.Parallel()
	air := func(topDown bool) *Mover {
		m := testMover()
		m.values = m.data
		m.flags |= fellFlag | m.r.inAir | touchingFlag
		m.Position = [3]float64{0, 100, 0}
		m.AirTicks = 7
		if topDown {
			m.StartTopDown(TopDownFields{Floor: TopDownNoFloor})
		}
		return m
	}
	m := air(true)
	for frame := range 80 {
		s := tickState{frame: frame, dt: 0.016, axes: [2]float64{0, 1}}
		m.groundPhase(&s, nil, false)
		if s.hasGround {
			t.Fatalf("frame %d: phase 1 found ground", frame)
		}
	}
	if m.AirTicks != 7 {
		t.Fatalf("air ticks %d after 80 top-down ticks, want 7 held (top-down skips the air-tick count)", m.AirTicks)
	}
	if m.flags&touchingFlag != 0 || m.flags&fellFlag == 0 {
		t.Fatalf("flags %#x: want 0x20000 cleared and the fell flag kept", m.flags)
	}
	c := air(false)
	for frame := range 80 {
		s := tickState{frame: frame, dt: 0.016, axes: [2]float64{0, 1}}
		c.groundPhase(&s, nil, false)
	}
	if c.AirTicks != 87 {
		t.Fatalf("control: air ticks %d, want 87 (one a tick in the air)", c.AirTicks)
	}
	m.EndTopDown()
	if m.TopDown() {
		t.Fatal("class 13 still on after EndTopDown")
	}
}

// Phase 3 puts the spring offset at -pogo and its speed at 0, on the 1/1024 grid.
func TestTopDownViewSpringIsMinusThePogo(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.values = m.data
	m.springSpeed = 3
	m.StartTopDown(TopDownFields{Floor: TopDownNoFloor})
	m.topDownSpring()
	if want := quantise(f32(-f32(m.pogoNow()))); m.spring != want || m.springSpeed != 0 {
		t.Fatalf("spring %v speed %v, want %v and 0", m.spring, m.springSpeed, want)
	}
}

// Catches: the top-down tick keeping phase 3's exact -pogo as the offset past the tick. The step's grid at its end (:
// , unconditional) writes both offsets back from their u16 steps, so with Doomfist's range (-2.8, 1) the
// -0.5 of ends as 0xBF000200 and his body position is 2^-15 under the feet. MEASURED (kit
// run 20261114-070651, Meteor landing 13865): the client's #11081 (STUConfigVarGetEntityBasePosition y) was 0xB8000000, #7138 y 0x3F333133 against
// the server's 0 and 0.7, and the landing's sphere cast met the floor a frame early.
func TestTopDownViewTickEndsWithTheSpringOnItsGrid(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.values = m.data
	m.base.StandPogo = 0.5
	m.springLow, m.springHigh = f32(-2.8), 1
	m.StartTopDown(TopDownFields{Floor: TopDownNoFloor})
	m.topDownSpring()
	if m.spring != -0.5 {
		t.Fatalf("phase 3 offset %v, want -0.5 for the rest of the tick", m.spring)
	}
	m.onGrid()
	if got := math.Float32bits(float32(m.spring)); got != 0xBF000200 {
		t.Fatalf("offset after the tick's grid %08X, the client's BF000200", got)
	}
	if got := math.Float32bits(float32(m.BodyLift())); got != 0xB8000000 {
		t.Fatalf("body lift %08X, the client's B8000000 (-2^-15)", got)
	}
}
