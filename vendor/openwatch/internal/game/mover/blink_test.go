// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/roles"
)

// The blink's direction: an input inside the dead zone (the action's m_throttleThreshold, cfg +8) is the yaw's
// forward, one outside it is the input's own way on the ground plane.
func TestTheBlinksDeadZoneTurnsASmallInputAhead(t *testing.T) {
	t.Parallel()
	// 1/(1<<22) = 2^-22 = 2 float32 ULPs at |x|~1 (mantissa 23 bits); cross-CPU.
	approx := cmpopts.EquateApprox(1.0/(1<<22), 0)
	ahead := [2]float64{1, 0} // the yaw's forward is +x (sin, cos), its right +z (-cos, sin)
	if d := blinkDirection(5, 0, ahead, 0.1); !cmp.Equal(d, contacts.V3{1, 0, 0}, approx) {
		t.Fatalf("a right input of 5/127 inside the 0.1 dead zone goes %v, want ahead (1, 0, 0)", d)
	}
	if d := blinkDirection(127, 0, ahead, 0.1); !cmp.Equal(d, contacts.V3{0, 0, 1}, approx) {
		t.Fatalf("a full right input goes %v, want the right (0, 0, 1)", d)
	}
}

// The blink search puts a body on a flat floor its distance ahead, and short of a wall in its way by its capsule:
// the attempt's sweep stops at the wall and the landing walks the path back to a floor under it.
func TestTheBlinkLandsItsDistanceAheadOrShortOfAWall(t *testing.T) {
	t.Parallel()
	const size = 50.0
	floor := []collision.Triangle9{{-size, 0, -size, -size, 0, size, size, 0, size}, {-size, 0, -size, size, 0, size, size, 0, -size}}
	b := Blink{Distance: 7.5, DeadZone: 0.1, LiftGround: 1, DropGround: 1.5, LiftAir: 1, DropAir: 1}
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	for _, c := range []struct {
		name     string
		wall     float64 // the wall's x, facing -x; 0: none
		low, top float64 // the landing's x
	}{
		{"open floor", 0, 7.49, 7.51},
		{"wall at 5 m", 5, 4.3, 4.55},
	} {
		tris := append([]collision.Triangle9(nil), floor...)
		if c.wall > 0 {
			w := c.wall
			tris = append(tris, collision.Triangle9{w, 0, -size, w, size, size, w, size, -size}, collision.Triangle9{w, 0, -size, w, 0, size, w, size, size})
		}
		world := collision.NewWorld(tris, nil, nil, c.name, nil)
		m := ms.New([3]float64{}, 16384, world, DefaultData(), 0) // facing +x, on the floor
		at, ok := m.blinkTrace(b, 0, 0, [2]float64{1, 0})
		if !ok || at[0] < c.low || at[0] > c.top || math.Abs(at[1]) > 0.01 || math.Abs(at[2]) > 0.01 {
			t.Errorf("%s: the blink lands at %v (moved %v), want x in [%v, %v] on the floor", c.name, at, ok, c.low, c.top)
		}
	}
}
