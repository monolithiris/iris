// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/roles"
)

// solidWorld is a world with a floor at y 0 and one out-of-world solid from low to high.
func solidWorld(low, high float64) *collision.World { return solidWorldOver(0, low, high) }

// solidWorldOver is solidWorld with the floor at the height ground.
func solidWorldOver(ground float32, low, high float64) *collision.World {
	const r = 20.0
	c := func(k int) [3]float64 {
		p := [3]float64{-r, low, -r}
		if k&1 != 0 {
			p[0] = r
		}
		if k&2 != 0 {
			p[1] = high
		}
		if k&4 != 0 {
			p[2] = r
		}
		return p
	}
	var box []props.Triangle
	for _, q := range [][4]int{{0, 1, 3, 2}, {4, 5, 7, 6}, {0, 1, 5, 4}, {2, 3, 7, 6}, {0, 2, 6, 4}, {1, 3, 7, 5}} {
		box = append(box, props.Triangle{A: c(q[0]), B: c(q[1]), C: c(q[2]), Mask: collision.OutOfWorld},
			props.Triangle{A: c(q[0]), B: c(q[2]), C: c(q[3]), Mask: collision.OutOfWorld})
	}
	floor := props.Shape{
		Vertices: []props.Vec{{-r, ground, -r}, {-r, ground, r}, {r, ground, r}, {r, ground, -r}},
		Records: []props.Record{
			{A: 0, B: 1, C: 2, W0: -1, W1: -1, W2: -1, Mask: collision.Mover},
			{A: 0, B: 2, C: 3, W0: -1, W1: -1, W2: -1, Mask: collision.Mover},
		},
	}
	return (&collision.Cache{Meshes: []props.Shape{floor}, OutOfWorld: box}).World(nil)
}

// drop is a body that falls from y 5 for at most 3 s: the ticks it was in the air in the solid, and whether it was told out of
// the world. During, when not nil, runs once the body has fallen under y 1.
func drop(t *testing.T, w *collision.World, during func(m *Mover)) (m *Mover, inside int, told bool) {
	t.Helper()
	if len(w.Solids()) != 1 {
		t.Fatalf("%d solids, want one", len(w.Solids()))
	}
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m = ms.New([3]float64{0, 5, 0}, 0, w, DefaultData(), collision.Mover)
	for frame := 1; frame <= 180; frame++ {
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Subframe: commands.NoSubframe}, 0.016, frame)
		at, _, out := m.TakeOutOfWorld()
		if out && m.Airborne() && at[1] >= w.Solids()[0].Max[1]-outOfWorldDepth {
			t.Fatalf("told in the air, at %v", at)
		}
		if _, in := w.OutOfWorld(m.Position); in && m.Airborne() {
			inside++
		}
		if out {
			return m, inside, true
		}
		if during != nil && m.Position[1] < 1 {
			during(m)
			during = nil
		}
	}
	return m, inside, false
}

// Catches (#761): a body in the air told out of the world when it falls into the floor of the spectator's camera, and one that
// lands in that floor, or on ground under it, not told: it would stay alive in the pit.
func TestABodyIsOutOfTheWorldWhereItLandsInOrUnderAnOutOfWorldSolid(t *testing.T) {
	t.Parallel()
	for name, heights := range map[string][2]float64{"In": {-1, 3}, "Under": {2, 3}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, inside, told := drop(t, solidWorld(heights[0], heights[1]), nil)
			if inside == 0 {
				t.Fatal("the body never fell through the solid")
			}
			if !told {
				t.Errorf("the body stands at %v and is not told (airborne %v)", m.Position, m.Airborne())
			}
		})
	}
}

// Catches: a body that fell through a solid told out of the world after a respawn moved it, or after it saved itself and stands over
// the solid.
func TestABodyThatLeftAnOutOfWorldSolidIsNotTold(t *testing.T) {
	t.Parallel()
	if m, inside, told := drop(t, solidWorld(2, 3), func(m *Mover) { m.Relocate([3]float64{5, 0, 5}) }); inside == 0 || told {
		t.Errorf("a body relocated to %v after %d ticks in the solid: told %v", m.Position, inside, told)
	}
	saved := func(m *Mover) {
		m.through, m.wentThrough = m.World().Solids()[0], true
	}
	if m, _, told := drop(t, solidWorld(-3, -1), saved); told || m.wentThrough {
		t.Errorf("a body that stands at %v over the solid it left: told %v, still in it %v", m.Position, told, m.wentThrough)
	}
}

// Catches: a body over a deep pit that falls on, long after the solid it went through, and so past the time a push counts.
func TestABodyDeepUnderAnOutOfWorldSolidIsToldInTheAir(t *testing.T) {
	t.Parallel()
	m, inside, told := drop(t, solidWorldOver(-60, 2, 3), nil)
	if inside == 0 || !told || !m.Airborne() {
		t.Fatalf("a body at %v after %d ticks in the solid: told %v, in the air %v", m.Position, inside, told, m.Airborne())
	}
	if deep := 3 - m.Position[1]; deep > outOfWorldDepth+1 {
		t.Errorf("told %.1f m under the solid's top, want %d", deep, outOfWorldDepth)
	}
}
