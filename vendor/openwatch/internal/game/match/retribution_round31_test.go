// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
)

// Round 31 (docs/RETRIBUTION.md): every arrival over the map's own collision, the tagged specials of a budgeted entry.

// placeBreach has the player place the breaching device (0x105C's prompt), as the route test does.
func (a *bench) placeBreach(p *Player) {
	a.live(2, p)
	p.mover.Position = [3]float64{-91, 3.15, -100.5}
	a.live(2, p)
	for i := 0; i < 3; i++ {
		frame := commandsOf(p) + 1
		at := p.mover.Position
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = at
		a.run(0.016)
	}
}

// Catches (round 31, item 2, live round 27: "since bots get stuck the game can't progress, no ships spawn in"): the whole
// route over the map's own collision, every unit killed once its arrival is over: a unit that never lands holds its entry and
// the route stalls.
func TestARetributionsWholeRouteOverTheMapsCollision(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	lib := gameModels(t)
	game, _ := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Collision = lib
	a.m = New(&deps, game, guidname.CardRetributionStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	a.spawn(p)
	wholeRoute(t, a, p)
}

// collisionBench is a Retribution bench over the map's own collision (skipped without the install), in its play stage.
func collisionBench(t *testing.T, card uint64) (*bench, *Player) {
	t.Helper()
	lib := gameModels(t)
	game, _ := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Collision = lib
	a.m = New(&deps, game, card, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	a.spawn(p)
	a.runToPlay()
	if a.m.baseWorld() == nil {
		t.Skip("the map's collision did not load")
	}
	return a, p
}
