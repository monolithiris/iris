// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/mover"
)

func TestAMapGraphCanMoveAPlayerAndPublishTheForcedMove(t *testing.T) {
	p := &Player{body: 7, hasBody: true, mover: &mover.Mover{Position: [3]float64{1, 2, 3}}}
	m := &Match{players: []*Player{p}}
	if !(objectHost{m}).MoveTo(7, [3]float64{10, 20, 30}) {
		t.Fatal("the map graph could not move a player's body")
	}
	if p.feet() != ([3]float64{10, 20, 30}) || !p.teleported || p.mover.Break() == 0 {
		t.Fatalf("the map graph did not publish a discontinuous move: feet %v, forced %v, break %d", p.feet(), p.teleported, p.mover.Break())
	}
}
