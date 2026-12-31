// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/roles"
)

// The step's probe stands at the body's place as the parent's frame holds it now (the place the carry record
// measures from), not where the body stood before the carrier moved: on Lijiang's spawn door (stock replay s35, frames 4196 to
// 4245 every 7th) the swinging leaf took the body 0.46 m along in a tick, the server probed the old place, met the door step under it
// and left the feet 0.44 m under the step where the client stood on the leaf.
func TestAParentedBodyProbesAtTheCarriedPlace(t *testing.T) {
	t.Parallel()
	const s, edge = 40.0, 2.0
	world := collision.NewWorld([]collision.Triangle9{{-s, 0, -s, -s, 0, s, s, 0, s}, {-s, 0, -s, s, 0, s, s, 0, -s}}, nil, nil, "pad", nil).WithOverlay(pad{edge: edge})
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{edge - 0.3, beltTop, 0}, 16384, world, DefaultData(), collision.Mover)
	at := [3]float64{edge - 0.3, beltTop, 0}
	m.SetCarrier(func(entity, node uint32, before bool) ([3]float64, props.Quat, bool) {
		return at, props.Quat{0, 0, 0, 1}, entity == 77
	})
	m.parent, m.parentSub, m.local = 77, 0, [3]float64{}
	m.velocityOf = 77
	at[0] = edge + 0.3 // the carrier took the body's place 0.6 m along, onto its top
	m.carry(1.0/64, 0)
	if m.carryShift[0] < 0.59 {
		t.Fatalf("carry %v, want 0.6 m along x", m.carryShift)
	}
	ground, ok, _ := m.probe(1.0 / 64)
	if !ok || ground.Owner != 77 {
		t.Fatalf("the probe met %+v (ok %v), want the carrier's top (77) under the carried place x %.2f, not the floor where the body stood (x %.2f)", ground, ok, at[0], m.Position[0])
	}
	m.carryShift = [3]float64{} // no carry: the probe is where the body stands, off the carrier's top
	if ground, ok, _ = m.probe(1.0 / 64); ok && ground.Owner == 77 {
		t.Fatalf("with no carry the probe met the carrier's top at x %.2f", m.Position[0])
	}
}
