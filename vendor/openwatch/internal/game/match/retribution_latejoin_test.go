// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
)

// Catches (user, live 7cc6ed57, match A677, 2026-11-09): matchmaking made a solo Retribution match 10 s before its player
// connected. 0x100B's own 10 s fallback (n1194 -> n1190) began the setup with the opening movie at 10.0 s, before anyone was in,
// and the 0x691 of the player's world entry then moved the stage on to 3 (n1074: #59 + 1): no movie, no hero select, a hero the
// server picked. The player who comes in late still gets the movie and the line-up's hero select, and plays his pick.
func TestARetributionPlayerWhoJoinsTenSecondsLateGetsTheMovieAndTheHeroSelect(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Retribution")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Log = parentRuleLog{t}
	a.m = New(&deps, game, guidname.CardRetributionStoryNormal, func(server.Player) {})
	p := a.add(gamehost.PlayerSpec{Account: 1, Name: "A", Team: 0}) // made by matchmaking: in the match, not connected
	a.run(10.2)
	if s := a.m.stage(); s != 2 || a.m.mode.Comp.Running(archives.MovieGraph) == nil {
		t.Fatalf("10 s in, before the player: stage %d, movie %v (want 0x100B's own fallback into the setup)", s, a.m.mode.Comp.Running(archives.MovieGraph) != nil)
	}
	box := &testBox{clock: &a.tick, stock: stockChecker(t, a.m.deps.Graphs), mapGUID: a.m.maps.MapGUID, t: t}
	p.Attach(box)
	a.boxes[p] = box
	a.run(2.3)
	a.m.MapLoaded(p, a.now)
	a.run(1.5)
	if !p.spawned {
		t.Fatal("the player did not enter the world")
	}
	if s := a.m.stage(); s != 2 || a.m.mode.Comp.Running(archives.MovieGraph) == nil || p.hasBody {
		t.Fatalf("after the world entry: stage %d, movie %v, body %v (want the setup's movie on, no body)", s, a.m.mode.Comp.Running(archives.MovieGraph) != nil, p.hasBody)
	}
	// the player skips the movie (the vote of the team's one player), then the line-up's hero select is open
	for waited := 0.0; a.m.mode.Comp.Running(archives.MovieGraph) != nil; waited += 0.1 {
		if waited > 20 {
			t.Fatal("the player holds the skip button and the movie plays on")
		}
		p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Buttons: skipButton, Subframe: commands.NoSubframe}})
		a.run(0.1)
	}
	a.run(1)
	if a.m.stage() != 2 || p.hasBody || !p.selectOpen || !a.m.lineup(p) {
		t.Fatalf("after the movie: stage %d, body %v, select open %v, line-up %v", a.m.stage(), p.hasBody, p.selectOpen, a.m.lineup(p))
	}
	const cassidy = guidname.HeroCassidy
	a.pick(p, cassidy)
	for waited := 0.0; a.m.stage() < a.m.playStage(); waited += 0.5 {
		if waited > 120 {
			t.Fatalf("stage %d %.0f s after the pick", a.m.stage(), waited)
		}
		a.run(0.5)
	}
	a.run(0.5)
	if !p.hasBody || p.hero.GUID != cassidy {
		t.Fatalf("in the mission: body %v, hero %X (want the pick %X)", p.hasBody, p.hero.GUID, uint64(cassidy))
	}
}
