// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/barred"
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/script/roles"
)

// Catches: class 13's floor raised by plain ground (612c21ab). takes the height only when the query is true: a way
// that enters a damage area. On plain ground the floor stays the node's, or a roof the body left would keep it up.
func TestTopDownViewsFloorRisesOnlyAtABarredPlace(t *testing.T) {
	t.Parallel()
	step := func(areas func(from, to [3]float64) ([3]float64, bool)) float64 {
		ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
		world := boxWorld([3]float64{-5, 0, -5}, [3]float64{5, 1, 5}) // plain ground under the body
		m := ms.New([3]float64{0, 3, 0}, 0, world, DefaultData(), 0x8)
		m.StartTopDown(TopDownFields{Floor: -10000000})
		m.UseDamageAreas(areas, barred.Height)
		td := m.topDownOn()
		m.topDownStep(td, 0.016)
		return td.Floor
	}
	if got := step(nil); got != TopDownNoFloor {
		t.Errorf("plain ground: floor %v, want %v", got, TopDownNoFloor)
	}
	// The cast shortens the way to the ground, so an area under the ground is not reached (the cast's category meets the map's triangles).
	under := func(from, to [3]float64) ([3]float64, bool) { return [3]float64{from[0], -1, from[2]}, to[1] < 0 }
	if got := step(under); got != TopDownNoFloor {
		t.Errorf("a damage area under the ground: floor %v, want %v", got, TopDownNoFloor)
	}
	barredAt := func(from, to [3]float64) ([3]float64, bool) { return [3]float64{from[0], 2, from[2]}, true }
	if got := step(barredAt); got != 2 {
		t.Errorf("a damage area at 2 m: floor %v, want 2", got)
	}
}
