// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// Low on the wall, the held ride is lifted toward the entry's minimum vertical speed by how near the floor under it is
// (after the friction: + (MinUp - vy) * factor * 30 * dt, the factor 1 - depth/2 from status 4's
// floor ray). On luWall the floor's top is y = 1 and the ride starts about 1.7 m above it, so each early
// ride tick slows the climb by the wall friction less that lift; above 2 m the lift is gone.
func TestLucioRideLiftNearTheFloor(t *testing.T) {
	t.Parallel()
	s, l := luScene(t)
	s.drive(112*luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true})})
	m := l.mover
	prevV, prevY, prevRide := m.Velocity, m.Position[1], false
	checked := 0
	for i := 0; i < 90; i++ {
		s.drive(luTick, actor{l, steady(input{forward: 127, yaw: luRunYaw, held: true, buttons: luJump})})
		b := m.ClimbBlock()
		ride := b != nil && b.Status == luRideStatus
		if ride && prevRide {
			var minUp float64
			for _, e := range m.Climb.Entries {
				if e.ID == b.Entry {
					minUp = e.MinUpSpeed
				}
			}
			d := m.Values()
			plane := math.Hypot(prevV[0], prevV[1]) // the wall is z = 52: the velocity along it is (x, y)
			rate := d.DecelGroundBase*d.RunForward + math.Max(0, plane-d.DecelGroundBaseSpeed)*d.DecelGroundPerSpeed
			want := prevV[1] * (1 - luTick*rate/plane)
			if want < minUp { // the spring runs after the friction and reads the slowed speed
				factor := math.Max(math.Min(1-(prevY-1)*0.5, 1), 0)
				want += (minUp - want) * factor * 30 * luTick
			}
			if math.Abs(m.Velocity[1]-want) > 5e-4 {
				t.Errorf("tick %d at y %.3f: vertical speed %.5f, want %.5f (from %.5f, min %.2f)", i, prevY, m.Velocity[1], want, prevV[1], minUp)
			}
			checked++
		}
		prevV, prevY, prevRide = m.Velocity, m.Position[1], ride
	}
	if checked < 20 {
		t.Fatalf("only %d ride ticks checked", checked)
	}
}
