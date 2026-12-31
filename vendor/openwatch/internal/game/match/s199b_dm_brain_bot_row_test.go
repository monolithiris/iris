// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// s199b: in Deathmatch a bot with a running AI brain (a room's AI player, an admin bot that fights) still had no scoreboard row:
// s199 started the team controller 0xF74 only for passive bots, because with it the brain bots of TestS101 stood and never
// fired. The cause was the bench: its step gave every player whose controller runs an empty command of the tick's frame, a bot
// too, so the bot's own command of that frame (stepHeroBots) came second and was dropped as a repeat; no live path sends a bot
// a command. A second cause hid behind the first: addBot asked startBotController what bot it made before its maker said
// (fillTeam, SetAI and the dummies set fill, customAI and dummy after it returned), so only the AI-graph test kept such bots
// out; the kind now comes with addBot. Asserts: two room AI players and an admin bot that fights each run their controller and their brain, each is in
// the mode's player list 0x2C2A once (one 0xF75 row section each), a bot's kill scores on its controller (0x9C3), and a dead
// bot is brought back by the graphs (RespawnFromGraph) and fights on with its brain.
func TestS199bDeathmatchBrainBotsAreListedScoreAndRespawn(t *testing.T) {
	t.Parallel()
	const soldier uint64 = guidname.HeroSoldier76
	a, ps := deathmatchBench(t, 1, nil)
	p := ps[0]
	a.m.custom.On = true // the room's AI players reach a custom game's match alone (SetAI)
	a.m.SetAI([]gamehost.AISpec{
		{ID: 0x7A00000000000001, Hero: soldier, Team: 0, Difficulty: 3},
		{ID: 0x7A00000000000002, Hero: soldier, Team: 0, Difficulty: 3},
	})
	for k := 0; k < 5*62 && len(a.m.heroBots()) < 2; k++ {
		a.step()
	}
	if _, err := a.m.SpawnBot(p, guidname.HeroSoldier76, gamehost.BotOptions{}); err != nil {
		t.Fatalf("spawn bot: %v", err)
	}
	a.run(3)
	bots := a.m.heroBots()
	if len(bots) != 3 {
		t.Fatalf("%d bots, want 2 room AI players and the admin bot", len(bots))
	}
	for _, b := range bots {
		if b.controller == nil || b.bot.brain == nil || b.bot.brain.failed {
			t.Fatalf("%s (room AI %v): controller %v, brain %v", b.Describe(), b.bot.customAI != 0, b.controller != nil, b.bot.brain != nil)
		}
	}
	list, _ := modeVar(a.m.modePlay.mode, 0x2C2A).(expr.Array)
	ids := map[uint32]int{}
	for _, v := range list {
		ids[expr.ToEntity(v)]++
	}
	if len(ids) != 4 || ids[p.entity] != 1 {
		t.Errorf("player list 0x2C2A %v, want the player and the 3 bots once each", list)
	}
	for _, b := range bots {
		if ids[b.entity] != 1 {
			t.Errorf("%s is %d times in 0x2C2A, want once", b.Describe(), ids[b.entity])
		}
	}
	sections := 0
	for _, inst := range a.m.modePlay.mode.Comp.Instances() {
		if inst.Graph.Index == 0xF75 && inst.Section != 0 {
			sections++
		}
	}
	if sections != 4 {
		t.Errorf("the server runs %d 0xF75 row sections, want 4", sections)
	}
	// The kill's point is read on the tick it lands: the brain bots fight on, and within the next seconds the killer may
	// win another fight (the idle player is killed about 1.4 s later), which would count a second, rightful point.
	killer, victim := bots[0], bots[1]
	before := dmScore(killer)
	a.m.combat.Kill(victim, killer)
	for i := 0; i < 2*62 && dmScore(killer) == before; i++ {
		a.step()
	}
	if got := dmScore(killer); got != before+1 {
		t.Errorf("%s's score after its kill is %d, want %d", killer.Describe(), got, before+1)
	}
	if !victim.RespawnFromGraph() {
		t.Errorf("the dead bot's respawn is not the graphs'")
	}
	back := false
	for i := 0; i < 15*62 && !back; i++ {
		a.step()
		back = victim.hasBody && !a.m.combat.IsDead(victim)
	}
	if !back {
		t.Fatalf("the bot is not back 15 s after its death")
	}
	a.run(3)
	if br := victim.bot.brain; br == nil || br.failed || victim.controller == nil {
		t.Errorf("the respawned bot has no running brain or controller")
	}
}

func TestDeathmatchRemovesARoomAIFromTheScoreboard(t *testing.T) {
	t.Parallel()
	a, players := deathmatchBench(t, 1, nil)
	viewer := players[0]
	view := viewOf(t, a, viewer)
	a.ackDelay(viewer, 4, nil)
	a.m.custom.On = true
	a.m.SetAI([]gamehost.AISpec{
		{ID: 0x7A00000000000001, Hero: guidname.HeroSoldier76, Team: 0, Difficulty: 3},
	})
	a.run(3)
	bots := a.m.heroBots()
	if len(bots) != 1 {
		t.Fatalf("got %d room AI players, want 1", len(bots))
	}
	bot := bots[0].entity
	player := viewer.entity
	mode := a.m.modePlay.mode
	const participants, rankedPlayers = 0x1D8E, 0x2C2A
	for _, list := range []int{participants, rankedPlayers} {
		ids := expr.Entities(modeVar(mode, list))
		if !slices.Contains(ids, bot) || !slices.Contains(ids, player) {
			t.Fatalf("list %X before removal has %X, want the player %08X and bot %08X", list, ids, player, bot)
		}
	}
	if ids := expr.Entities(view.Var(GameModeEntity, 0, rankedPlayers)); !view.Exists(bot) || !slices.Contains(ids, bot) {
		t.Fatalf("room AI %08X is missing from the client's initial scoreboard %08X", bot, ids)
	}

	a.m.SetAI(nil)
	a.run(2)
	for _, list := range []int{participants, rankedPlayers} {
		if ids := expr.Entities(modeVar(mode, list)); !slices.Equal(ids, []uint32{player}) {
			t.Errorf("list %X after removal has %X, want only the player %08X", list, ids, player)
		}
	}
	if view.Exists(bot) {
		t.Error("the removed room AI's controller remains on the client")
	}
	if ids := expr.Entities(view.Var(GameModeEntity, 0, rankedPlayers)); !slices.Equal(ids, []uint32{player}) {
		t.Errorf("the client's scoreboard after removal has %08X, want only the player %08X", ids, player)
	}
}
