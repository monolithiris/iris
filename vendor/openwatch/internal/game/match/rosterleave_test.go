// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/gamehost"
)

func TestFreeForAllModeStopsTheDepartedPlayersRosterScript(t *testing.T) {
	t.Parallel()
	a, players := deathmatchBench(t, 2, nil)
	leaving := players[1]
	instances := a.m.modePlay.mode.Comp.Instances()
	watcher := slices.IndexFunc(instances, func(inst *runtime.Instance) bool {
		if inst.Graph.Index != 0x104B || inst.Stopped {
			return false
		}
		v := inst.FindVar(expr.InstanceScope, 3179, false)
		return v != nil && v.Value() == (expr.Entity{ID: leaving.entity})
	})
	if watcher < 0 {
		t.Fatal("the mode did not start the player's roster script")
	}
	script := instances[watcher]
	a.m.Leave(leaving, "left")
	a.step()
	if !script.Stopped {
		t.Fatal("the mode's roster script did not observe the player's departure")
	}
}

func TestFreeForAllRosterDropsPlayersWhoLeave(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		snowball bool
		drop     bool
	}{{"Deathmatch leave", false, false}, {"Snowball disconnect", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			var a *bench
			var watcher, leaving *Player
			if tc.snowball {
				const ecopointWinter = 0x080000000000070D
				game, ok := testDeps(t).Maps.Find(ecopointWinter, snowballDeathmatchMode, "Snowball Deathmatch", true, []int{8})
				if !ok {
					t.Fatal("no Snowball Deathmatch on Ecopoint")
				}
				a = newBenchCard(t, game, 0x0630000000000107, nil)
				watcher, leaving = a.join(1, "Watcher", 0), a.join(2, "Leaving", 0)
				a.spawn(watcher)
				a.spawn(leaving)
				for end := a.now + 55; a.now < end && !a.m.controlReleased(); {
					a.run(0.5)
				}
				if !a.m.controlReleased() {
					t.Fatal("Snowball Deathmatch did not start")
				}
			} else {
				var players []*Player
				a, players = deathmatchBench(t, 2, nil)
				watcher, leaving = players[0], players[1]
			}
			view := viewOf(t, a, watcher)
			seen := map[*Player]int{}
			step := func() { a.step(); ackMode(a, seen, watcher) }
			hud := func() []uint32 { return expr.Entities(view.Var(GameModeEntity, 0, 11306)) }
			for end := a.now + 6; a.now < end && (!slices.Contains(hud(), leaving.entity) || !view.Exists(leaving.entity)); {
				step()
			}
			if !view.Exists(leaving.entity) || !slices.Contains(hud(), leaving.entity) {
				t.Fatalf("the departing player was not visible in the client roster %08X", hud())
			}
			if tc.drop {
				a.m.Disconnected(leaving)
			}
			a.m.Leave(leaving, "left")
			for end := a.now + 2; a.now < end; {
				step()
			}
			if view.Exists(leaving.entity) {
				t.Fatal("the departed controller was not destroyed on the client")
			}
			if got := hud(); slices.Contains(got, leaving.entity) || !slices.Contains(got, watcher.entity) {
				t.Errorf("the client HUD and TAB list is %08X after a departure; want only %08X", got, watcher.entity)
			}
			body := view.Entity(GameModeEntity).Body
			rows := 0
			for id, record := range body.Records {
				if record.Graph == 0xF75 && record.IndexProxy != nil && body.States[[2]int{id, 59}] {
					rows++
				}
			}
			if rows != 1 {
				t.Errorf("the client has %d active FFA scoreboard rows after a departure, want 1", rows)
			}
		})
	}
}

func TestTeamRosterDestroysTheControllerWhenAPlayerLeaves(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapKingsRow, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no King's Row Hybrid")
	}
	a := newBenchWith(t, game, nil)
	watcher, leaving := a.join(1, "Watcher", 0), a.join(2, "Leaving", 1)
	for _, p := range []*Player{watcher, leaving} {
		a.spawn(p)
		a.pick(p, strikeHero)
	}
	view := viewOf(t, a, watcher)
	a.run(2)
	if !view.Exists(leaving.entity) {
		t.Fatal("the opponent's controller never reached the client")
	}
	a.m.Disconnected(leaving)
	a.m.Leave(leaving, "left")
	a.run(0.5)
	if view.Exists(leaving.entity) {
		t.Fatal("the departed controller remains on the client")
	}
}

func TestFreeForAllLeaveKeepsTheFinalStandings(t *testing.T) {
	t.Parallel()
	a, players := deathmatchBench(t, 4, func(d *Deps) {
		d.Settings.Rules = map[int]expr.Value{dmLimitRule: 3}
	})
	leader := players[2]
	for _, victim := range []*Player{players[0], players[1], players[3]} {
		a.m.combat.Kill(victim, leader)
		a.run(1)
	}
	for end := a.now + 6; a.now < end && modeStage(a) < stageRoundEnd; {
		a.run(0.2)
	}
	if stage := modeStage(a); stage < stageRoundEnd {
		t.Fatalf("the mode did not reach final standings at stage %d with score %d", stage, dmScore(leader))
	}
	runner := a.m.modePlay.mode
	before := slices.Clone(expr.Entities(modeVar(runner, 11306)))
	if len(before) != len(players) {
		t.Fatalf("final standings before leave are %08X, want all %d players", before, len(players))
	}
	a.m.Leave(players[1], "left")
	a.run(0.5)
	if after := expr.Entities(modeVar(runner, 11306)); !slices.Equal(after, before) {
		t.Errorf("final standings changed from %08X to %08X after leave", before, after)
	}
}

func TestCustomFreeForAllOwnerEndKeepsTheRankedRoster(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapTempleOfAnubis, deathmatchMode, "", true, []int{2})
	if !ok {
		t.Skip("no data for Temple of Anubis Deathmatch")
	}
	a := newCustomBench(t, game, Custom{On: true, ModeRules: []gamehost.HeroSetting{
		{ID: 0x25C8, Kind: gamehost.SettingEnum, Bits: startManual},
	}})
	a.m.StartGameMode()
	viewer, leaving := a.join(1, "A", 0), a.join(2, "B", 0)
	view := viewOf(t, a, viewer)
	a.ackDelay(viewer, 4, nil)
	for _, p := range []*Player{viewer, leaving} {
		a.spawn(p)
		a.pick(p, strikeHero)
	}
	for end := a.now + 90; a.now < end && modeStage(a) < stageRound; {
		a.run(1)
	}
	a.run(3)
	if got := modeStage(a); got != stageRound {
		t.Fatalf("stage %d, want the match (%d)", got, stageRound)
	}
	runner := a.m.modePlay.mode
	const rankedPlayers, results = 11306, 0x0240000000000695
	before := slices.Clone(expr.Entities(modeVar(runner, rankedPlayers)))
	if len(before) != 2 || !slices.Contains(before, viewer.entity) || !slices.Contains(before, leaving.entity) {
		t.Fatalf("ranked roster before owner end is %08X, want %08X and %08X", before, viewer.entity, leaving.entity)
	}
	if ids := expr.Entities(view.Var(GameModeEntity, 0, rankedPlayers)); !view.Exists(leaving.entity) || !slices.Equal(ids, before) {
		t.Fatalf("the client starts with ranked roster %08X, want %08X", ids, before)
	}

	a.m.EndMatch()
	a.step()
	if !a.m.GameOver() || runner.Raised(results) {
		t.Fatal("owner end must finish the server match without the authored results signal")
	}
	a.m.Leave(leaving, "left")
	a.run(0.5)
	if after := expr.Entities(modeVar(runner, rankedPlayers)); !slices.Equal(after, before) {
		t.Errorf("ranked roster changed from %08X to %08X after a player left an owner-ended match", before, after)
	}
	if ids := expr.Entities(view.Var(GameModeEntity, 0, rankedPlayers)); view.Exists(leaving.entity) || !slices.Equal(ids, before) {
		t.Errorf("the client has departed controller %t and ranked roster %08X, want controller destroyed and roster %08X", view.Exists(leaving.entity), ids, before)
	}
}
