// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: made entities the client builds with its movement component 28 through a class other than STUMirroredAnimComponent /
// STUParametricMovementComponent (clientcomp.HasMovement) got a create state and no record after it; the client presents an entity it does not
// predict from that component's ring, so it held the create state. Zarya's Graviton
// Surge 0x03E2 (STUSimpleMovementComponent = 32, which adds 28), made where its projectile comes down, had a create
// state and no record: it gets its standing records (every frame of its first second) at the server's place.
func TestTheGravitonSurgeIsToldWhereItStands(t *testing.T) {
	t.Parallel()
	z := surgeScene(t)
	records, off := 0, 0.0
	for i := 0; i < 60; i++ {
		in := input{}
		if i < 31 {
			in = input{buttons: zBtnUltimate, pitch: 500}
		}
		z.play(0.016, in)
		surges := z.madeOf(guidname.EntityGravitonSurge)
		for _, u := range z.a.m.RemoteMovements(z.zarya) {
			if len(surges) == 1 && u.Entity == surges[0].ID && u.Movement != nil {
				records++
				c := surges[0].Position
				off = max(off, distance3(u.Movement.Position, [3]float64{c.X, c.Y, c.Z}))
			}
		}
	}
	if len(z.madeOf(guidname.EntityGravitonSurge)) != 1 {
		t.Fatal("no Graviton Surge 0.96 s after the ultimate")
	}
	t.Logf("surge: %d records, worst %.3f m off", records, off)
	if records == 0 {
		t.Fatal("the Graviton Surge got no movement record; the client would hold its create state only")
	}
	if off > 0.05 {
		t.Errorf("its records stood up to %.3f m off the server's place; want within 5 cm", off)
	}
}
