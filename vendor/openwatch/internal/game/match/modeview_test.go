// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"slices"
	"testing"

	"openwatch/internal/catalog"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// The client's "Waiting for players" is the mode graph's IntSwitch on its own instance variable 0x3B (stage 0) on the client's
// mode entity (the first entity with component 114, the 16B2 create), and its attack/defend line compares 0x2A2B with the local
// team (0x1FEB n23). So the client must hold an instance of the mode graph on that entity, and the records it is sent must carry
// the stage past 0 once both teams are in, and 0x2A2B on the attack modes. Read from the records as the client applies them
// (package clientview), on Numbani, Nepal and King's Row (nb4). Passes on the w103-era base (8a20e6c2) too: with the create
// acknowledged the wire carries the instance (graph F4A/EC2, instance 1), 0x3B = 1 and 0x2A2B = 1. Without the ack the client
// keeps the hand-written frames, which give the instance but only 0x517: stage 0, "Waiting for players".
func TestTheClientSeesTheModeLeaveWaitingForPlayers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name          string
		mapGUID, mode uint64
		attack        bool
	}{
		{"Numbani (hybrid)", guidname.MapNumbani, guidname.ModeEscort, true},
		{"Nepal (Control)", guidname.MapNepal, guidname.ModeControl, false},
		{"King's Row (hybrid)", guidname.MapKingsRow, guidname.ModeEscort, true},
	}
	for _, c := range cases {
		game := practice([2]int{1, 1})
		game.MapGUID, game.ModeGUID = c.mapGUID, c.mode
		game.Placeables = enteredOf(t, c.mapGUID, c.mode)
		a := newBenchWith(t, game, nil)
		blue := a.join(1, "blue", 0)
		view := viewOf(t, a, blue)
		red := a.join(2, "red", 1)
		for _, p := range []*Player{blue, red} {
			a.spawn(p)
		}
		if a.m.modePlay.mode == nil {
			t.Fatalf("%s: no mode runner", c.name)
		}
		modeGraph := a.m.modePlay.mode.Graph
		stage := -1.0
		// the client acknowledges every update of the mode entity, as the transport does (its create first: no frame goes before it)
		seen := map[*Player]int{}
		for i := 0; i < 1500 && stage <= 0; i++ {
			a.step()
			ackMode(a, seen, blue, red)
			stage = expr.ToFloat(view.Var(GameModeEntity, modeGraph, 0x3B), -1)
		}
		server := modeStage(a)
		inst := view.Instance(GameModeEntity, modeGraph)
		attackers := view.Var(GameModeEntity, 0, 0x2A2B)
		t.Logf("%s: server stage %d; client: mode entity exists %v, instance of graph %d = %d, 0x3B = %v, 0x2A2B = %v",
			c.name, server, view.Exists(GameModeEntity), modeGraph, inst, view.Var(GameModeEntity, modeGraph, 0x3B), attackers)
		if !view.Exists(GameModeEntity) {
			t.Errorf("%s: the client has no mode entity", c.name)
			continue
		}
		if inst == 0 {
			t.Errorf("%s: the client's mode entity has no instance of the mode graph %d", c.name, modeGraph)
		}
		if stage <= 0 {
			t.Errorf("%s: the client reads stage %v (Waiting for players) while the server is at %d", c.name, stage, server)
		}
		if c.attack {
			if team := expr.ToFloat(attackers, -1); team != 0 && team != 1 {
				t.Errorf("%s: the client reads the attacking team 0x2A2B = %v, want 0 or 1", c.name, attackers)
			}
		}
	}
}

// ackMode is the transport acknowledging every update of the mode entity the players were sent since the last call.
func ackMode(a *bench, seen map[*Player]int, players ...*Player) {
	for _, p := range players {
		box := a.boxes[p]
		for ; seen[p] < len(box.entities); seen[p]++ {
			u := box.entities[seen[p]]
			if ack, ok := u.Stream.(interface{ Arrived(int) }); ok && u.Entity == GameModeEntity {
				ack.Arrived(u.ChunkLast)
			}
		}
	}
}

// Graph-backed matches (queue cards, custom presets) on maps whose asset names a +0xF0 (Route 66 10F, Numbani B5, Ecopoint 29)
// take the mode's stage on the client and make no map entity: its legacy HUD graphs drew a second title over the mode's HUD
// (startMapEntity).
func TestGraphBackedMatchesMakeNoLegacyMapHUD(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		mapGUID, mode, card, preset uint64
		seats, stage                int
	}{
		{"Low Gravity Escort queue", guidname.MapRoute66, guidname.ModeEscort, 0x0630000000000033, 0, 6, stageSetup},
		{"Numbani Hybrid custom", guidname.MapNumbani, guidname.ModeHybrid, 0, 0, 1, stageSetup},
		{"Mystery Duel queue", guidname.MapEcopointAntarctica, guidname.ModeElimination, 0x063000000000001D, 0, 1, stageRound},
		{"Mystery Duel custom", guidname.MapEcopointAntarctica, guidname.ModeElimination, 0, 0x0FD0000000000021, 1, stageRound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, ok := testDeps(t).Maps.Find(tc.mapGUID, tc.mode, tc.name, false, []int{tc.seats, tc.seats})
			if !ok {
				t.Fatal("map and mode are unavailable")
			}
			var a *bench
			if tc.card != 0 {
				a = newBenchCard(t, game, tc.card, nil)
			} else {
				game.PremadeRuleset = tc.preset
				a = newCustomBench(t, game, Custom{On: true, Owner: 1})
			}
			defender := a.join(1, "defender", 1)
			attacker := a.join(2, "attacker", 0)
			view := viewOf(t, a, defender)
			for _, p := range []*Player{defender, attacker} {
				a.ackDelay(p, pingTrip, nil)
				a.spawn(p)
			}
			mode := a.m.modePlay.mode
			if mode == nil {
				t.Fatal("no mode graph")
			}
			stage := -1
			for range 1600 {
				stage = expr.ToInt(view.Var(GameModeEntity, mode.Graph, 0x3B), -1)
				if stage == tc.stage {
					break
				}
				if tc.stage == stageSetup {
					a.skipIdle(defender, 1)
				}
				a.step()
			}
			if stage != tc.stage {
				t.Fatalf("client received mode stage %d, want %d", stage, tc.stage)
			}
			def, ok := testDeps(t).Graphs.MapEntity(tc.mapGUID)
			if !ok {
				t.Fatalf("map %#x names no +0xF0", tc.mapGUID)
			}
			if a.m.mapEntity != 0 || mapEntityCreates(t, a, defender, def) != 0 {
				t.Errorf("a map entity %08X of %#x beside the mode graph (%d creates sent)", a.m.mapEntity, def, mapEntityCreates(t, a, defender, def))
			}
		})
	}
}

// The live doubled timer (2026-12-06, Eichenwalde and Numbani, queue): the map's +0xF0 runs 0xB5, whose client-only title n61
// ("WAITING FOR PLAYERS", n19 -> n23) under n57 sits on the HUD slot the mode's timer box uses (#11445) and no synced variable
// hides it; the client builds the graph itself from the entity's create. A graph-run match on such a map makes no map entity
// and sends no create of it.
func TestAGraphRunMatchOnALegacyTitleMapSendsNoMapEntity(t *testing.T) {
	for _, mapGUID := range []uint64{guidname.MapEichenwalde, guidname.MapNumbani} {
		t.Run(fmt.Sprintf("%#x", mapGUID), func(t *testing.T) {
			deps := testDeps(t)
			def, ok := deps.Graphs.MapEntity(mapGUID)
			if !ok {
				t.Fatalf("map %#x names no +0xF0", mapGUID)
			}
			if d, ok := deps.Graphs.Definition(def); !ok || !slices.ContainsFunc(d.Graphs, func(g graph.BodyGraph) bool { return g.Graph == 0xB5 }) {
				t.Fatalf("the +0xF0 %#x of map %#x does not run 0xB5", def, mapGUID)
			}
			game, ok := deps.Maps.Find(mapGUID, guidname.ModeHybrid, "", false, []int{1, 1})
			if !ok {
				t.Fatal("map and mode are unavailable")
			}
			a := newBenchWith(t, game, nil)
			blue := a.join(1, "blue", 0)
			red := a.join(2, "red", 1)
			for _, p := range []*Player{blue, red} {
				a.spawn(p)
			}
			a.run(2)
			if !a.m.modeFromGraph() {
				t.Fatal("the mode's graph does not run")
			}
			if a.m.mapEntity != 0 {
				t.Errorf("map entity %08X made of %#x", a.m.mapEntity, def)
			}
			if n := mapEntityCreates(t, a, blue, def); n != 0 {
				t.Errorf("the client got %d creates of the map's own definition %#x", n, def)
			}
		})
	}
}

// A Play vs AI match (live w103: one player, the AI's team filled with bots) must leave "Waiting for players" too: the bots of
// the AI's team are the other team's players. Server stage and the client's 0x3B, over the fill maps (nb4).
func TestAPlayVsAIMatchLeavesWaitingForPlayers(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	for i := range fillMaps[:3] {
		a := newBenchWith(t, fillGame(t, deps, i, []catalog.AITeam{{Team: 1, Level: 1}}, false), nil)
		p := a.join(1, "blue", 0)
		view := viewOf(t, a, p)
		a.spawn(p)
		if a.m.modePlay.mode == nil {
			t.Fatalf("%s: no mode runner", fillMaps[i].name)
		}
		modeGraph := a.m.modePlay.mode.Graph
		seen := map[*Player]int{}
		stage := -1.0
		for k := 0; k < 1500 && stage <= 0; k++ {
			a.step()
			ackMode(a, seen, p)
			stage = expr.ToFloat(view.Var(GameModeEntity, modeGraph, 0x3B), -1)
		}
		t.Logf("%s: %d bots on the AI team, server stage %d, client 0x3B %v, 0x2A2B %v", fillMaps[i].name, len(botsOf(a.m, 1)),
			modeStage(a), view.Var(GameModeEntity, modeGraph, 0x3B), view.Var(GameModeEntity, 0, 0x2A2B))
		if stage <= 0 {
			t.Errorf("%s: the client reads stage %v (Waiting for players), server stage %d", fillMaps[i].name, stage, modeStage(a))
		}
	}
}
