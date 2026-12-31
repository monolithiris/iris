// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"os"
	"slices"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/modescript"
	"openwatch/internal/gamehost"
	"openwatch/internal/testutil"
)

func TestFillersStartAtTheModesLiveSpawnPoints(t *testing.T) {
	deps := testDeps(t)
	for i, entry := range fillMaps {
		t.Run(entry.name, func(t *testing.T) {
			game := fillGame(t, deps, i, []catalog.AITeam{{Team: 1, Level: 1}}, true)
			a := newBenchWith(t, game, serverOnly(func(d *Deps) {
				d.Settings.VoiceSeed = 5317611474311958827
				if dir := os.Getenv("OW_COLLISION_CACHE"); entry.mapGUID == guidname.MapWatchpointGibraltar && dir != "" {
					lib, err := collision.NewLibrary(testutil.DataDir(t), dir, "", nil, quiet{})
					if err != nil {
						t.Fatal(err)
					}
					testutil.WaitFor(t, "collision", func() bool {
						return lib.WorldWhenReady(game.MapGUID, game.Name, &game.ModeGUID) != nil
					})
					d.Collision = lib
				}
			}))
			p, q := a.join(1, "blue", 0), a.join(2, "second", 0)
			for j := 0; j < 20*62 && !a.m.filled; j++ {
				a.step()
			}
			for team, want := range [2]int{4, 6} {
				bots := botsOf(a.m, team)
				if len(bots) != want {
					t.Errorf("team %d has %d fillers, want %d", team, len(bots), want)
				}
				points := a.m.liveCandidates(team)
				for _, b := range bots {
					if !slices.ContainsFunc(points, func(p spawnPoint) bool { return p.position == b.spawn.position }) {
						t.Errorf("%s on team %d started at %v, outside the live spawn list %v", b.name, team, b.spawn.position, points)
					}
					if !a.m.inServedRoom(team, b.feet()) {
						t.Errorf("%s's body spawned outside its served room at %v", b.name, b.feet())
					}
				}
			}
			atSpawns := func(stage int) {
				t.Helper()
				if got := modeStage(a); got != stage {
					t.Fatalf("stage %d, want %d", got, stage)
				}
				for team := range 2 {
					for _, b := range botsOf(a.m, team) {
						if !a.m.inServedRoom(team, b.feet()) || flat(b.spawn.position, b.feet()) > 1 {
							t.Errorf("%s on team %d left its spawn during stage %d: from %v to %v", b.name, team, stage, b.spawn.position, b.feet())
						}
					}
				}
			}
			a.run(7)
			atSpawns(modescript.StageWaiting)
			a.spawn(p)
			a.spawn(q)
			a.run(2)
			atSpawns(modescript.StageAssemble)
		})
	}
}

func TestEscortFillersUseTheNewRoomsAfterASideSwap(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{2, 2})
	if !ok {
		t.Skip("no Gibraltar Escort")
	}
	game.Fill = true
	a := newBenchCard(t, game, guidname.CardCompetitiveSeason32, serverOnly(nil))
	p, q := a.join(1, "blue", 0), a.join(2, "red", 1)
	for _, human := range []*Player{p, q} {
		a.spawn(human)
		a.pick(human, strikeHero)
	}
	untilControl(t, a, p)
	var bodies [2]uint32
	for team := range 2 {
		bots := botsOf(a.m, team)
		if len(bots) != 1 || !bots[0].hasBody {
			t.Fatalf("team %d has %d fillers, want one with a body", team, len(bots))
		}
		bodies[team] = bots[0].body
	}
	dead := botsOf(a.m, 1)[0]
	away := dead.feet()
	away[0] += 300
	dead.mover.Relocate(away)
	if !a.m.combat.Kill(dead, p) || a.m.combat.PendingRespawns() != 1 {
		t.Fatal("the dead first-round filler has no pending respawn")
	}
	if _, err := a.m.SetRemainingTime(p, 0.5); err != nil {
		t.Fatal(err)
	}
	var dropped [2]bool
	for i := 0; i < 62*120; i++ {
		a.skipIdle(p, stageBetween, 1)
		a.step()
		if modeStage(a) == modescript.StageAssemble {
			for team := range 2 {
				dropped[team] = dropped[team] || !botsOf(a.m, team)[0].hasBody
			}
		}
		if defend, ok := a.m.sideTeam(gamehost.SideDefend); modeStage(a) == stageSetup && ok && defend == 1 {
			break
		}
	}
	if defend, ok := a.m.sideTeam(gamehost.SideDefend); modeStage(a) != stageSetup || !ok || defend != 1 {
		t.Fatalf("No second setup. Stage %d, defending team %d (%v)", modeStage(a), defend, ok)
	}
	if got := a.m.combat.PendingRespawns(); got != 0 {
		t.Errorf("%d stale respawns after the side swap, want 0", got)
	}
	for team := range 2 {
		b := botsOf(a.m, team)[0]
		if !dropped[team] || !b.hasBody || b.body == bodies[team] || !a.m.inServedRoom(team, b.feet()) {
			t.Errorf("%s's second-round body %08X (first body %08X, dropped %v) stands at %v, want a new body in team %d's current room", b.name, b.body, bodies[team], dropped[team], b.feet(), team)
		}
	}
}

func TestRoomAICanMoveOncePlayersEnterAManualStartGame(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", false, []int{2, 2})
	if !ok {
		t.Skip("no Anubis Assault")
	}
	a := newCustomBench(t, game, Custom{
		On:        true,
		ModeRules: []gamehost.HeroSetting{{ID: 0x25C8, Kind: gamehost.SettingEnum, Bits: startManual}},
		AI: []gamehost.AISpec{
			{ID: 1, Team: 0, Hero: strikeHero, Difficulty: 1},
			{ID: 2, Team: 1, Hero: strikeHero, Difficulty: 1},
		},
	})
	p := a.join(1, "blue", 0)
	a.run(3)
	var teamBots [2]*Player
	for team := range 2 {
		bots := botsOf(a.m, team)
		if len(bots) != 1 {
			t.Fatalf("team %d has %d AI players, want one", team, len(bots))
		}
		teamBots[team] = bots[0]
		if b := teamBots[team]; flat(b.spawn.position, b.feet()) > 1 {
			t.Errorf("%s left its spawn before the player loaded: from %v to %v", b.name, b.spawn.position, b.feet())
		}
	}
	a.spawn(p)
	a.pick(p, strikeHero)
	a.run(5)
	if stage := modeStage(a); stage != modescript.StageWaiting {
		t.Fatalf("stage %d, want the custom waiting stage", stage)
	}
	if b := teamBots[1]; flat(b.spawn.position, b.feet()) < 2 {
		t.Errorf("team 1's AI player stayed at %v after the player entered the waiting stage", b.feet())
	}
}
