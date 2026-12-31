// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Catches: a made unit that saw a foe farther than its engage state's reach taking no target (the server's own bound, INFERRED:
// a Nulltrooper's 0xD7C engage reaches 30 m), so a unit that saw the player at 40 m stood in its idle or ambush behaviour (the
// ambush 0xEB6 ends on AICanSeeTarget of the target it holds). The client's pick has no such bound: the table holds every
// candidate within the perception range and the selectors rate them (0xD7C's range selector
// rates out to 40 m). The engage range gates the fire only.
func TestAMadeUnitTakesAFoeItSeesBeyondItsEngageReach(t *testing.T) {
	a, p := uprisingMadeBench(t) // no map collision: every sight ray is clear
	a.uprisingToPlay([]*Player{p})
	f := p.feet()
	id, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: 0x040000000000184A, Maker: GameModeEntity, HasTeam: true, Team: 1,
		Position: expr.Vec3{X: f[0] + 40, Y: f[1], Z: f[2]}})
	if !ok {
		t.Fatal("no Nulltrooper")
	}
	unit := a.m.made.Get(id)
	engine, _, ok := a.m.made.AIOf(id)
	if !ok {
		t.Fatal("the Nulltrooper has no made controller")
	}
	var target uint32
	for range 20 {
		a.combatHeal(p)
		a.run(0.1)
		if target, _, _, _ = a.m.made.ShooterAim(id); target != 0 {
			break
		}
	}
	reach, _ := engine.EngageReach()
	if d := math.Hypot(unit.Position.X-f[0], unit.Position.Z-f[2]); target != p.body || d <= reach {
		t.Fatalf("a Nulltrooper %.1f m from the player it sees (its engage reaches %.0f m): target %X, want the player %X", d, reach, target, p.body)
	}
}
