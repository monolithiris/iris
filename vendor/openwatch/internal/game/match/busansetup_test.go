// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
)

// busanToSetup is a Control match on Busan at its setup, a second in: one player with fillers beside them and an AI team.
func busanToSetup(t *testing.T, library func(*Deps, catalog.GameMap) *collision.Library) (*bench, *Player) {
	t.Helper()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapBusan, guidname.ModeControl, "Control", false, []int{6, 6})
	if !ok {
		t.Skip("no Busan")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 3}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	var tune func(*Deps)
	if library != nil {
		lib := library(deps, game)
		tune = func(d *Deps) { d.Collision = lib }
	}
	a := newBenchWith(t, game, tune)
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	for i := 0; i < 120*62 && modeStage(a) != stageSetup; i++ {
		a.skipIdle(p, 1)
		a.step()
	}
	if modeStage(a) != stageSetup {
		t.Fatal("no setup within 120 s")
	}
	a.run(1)
	return a, p
}

// Catches: Busan's setup guards ordering everyone back every 1.5 s of the setup (their rooms are areas of the map, graph.areaRefs): the
// player's body was made again each time. The fillers walk off through the walls here, with no collision, and are ordered back rightly.
func TestBusansSetupLeavesThePlayerInTheirRoom(t *testing.T) {
	t.Parallel()
	a, p := busanToSetup(t, nil)
	body, made := p.body, 0
	for range 62 * 6 {
		a.step()
		if p.body != body {
			body = p.body
			made++
		}
	}
	if modeStage(a) != stageSetup {
		t.Fatalf("the setup ended within 7 s, stage %d", modeStage(a))
	}
	if made > 0 {
		t.Errorf("the player's body was made again %d times in 6 s of the setup", made)
	}
}
