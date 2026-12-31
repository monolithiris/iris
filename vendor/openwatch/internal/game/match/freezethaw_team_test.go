// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// Freezethaw (0x1A59) with one human and two test bots on the other team, started as `start ACC MAP 0x...46 2 CARD` makes it
// (matchmaker.PlayMap: 2 per team, the card's match): the bots' team keeps their bodies in its list (s1 n6
// STUConfigVarGameParticipantsBodyList, #2076, shared with the client by s151 n381) and counts them as its players
// (STUConfigVarGetNumPlayersOnTeam), so freezing both ends the round (s9 n29: that team had players and none is left free ->
// its true side, s41). Before, the list and the count were empty on the server and the client and the round went on with
// both bots frozen; live 2026-11-22 07:02 (78DF) the HUD read "WAITING FOR PLAYERS" over a capture clock that did not count.
func TestFreezethawsTestBotsArePlayersOfTheirTeam(t *testing.T) {
	t.Parallel()
	game, ok := testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, freezethawMode, "", false, []int{2, 2})
	if !ok {
		if game, ok = testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, freezethawMode, "", false, []int{2, 2}); !ok {
			t.Skip("no Freezethaw data")
		}
	}
	a := newBenchCard(t, game, freezethawCard, serverOnly(func(d *Deps) { d.Bots = &bots.Table{} }))
	p := a.join(1, "A", 0)
	view := viewOf(t, a, p)
	a.spawn(p)
	a.pick(p, guidname.HeroMei)
	var bs []*Player
	for range 2 {
		info, err := a.m.SpawnBot(p, guidname.HeroMei, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				bs = append(bs, b)
			}
		}
	}
	if len(bs) != 2 {
		t.Fatalf("bots %d, want 2", len(bs))
	}
	seen := map[*Player]int{}
	for i := 0; i < 62*60 && !stateOn(a.m.modePlay.mode.Comp, 0x1A59, 11).Active; i++ {
		a.step()
		ackMode(a, seen, p)
	}
	if !stateOn(a.m.modePlay.mode.Comp, 0x1A59, 11).Active {
		t.Fatal("the round never began")
	}
	for range 62 * 3 {
		a.step()
		ackMode(a, seen, p)
	}
	if n := (modeFacts{a.m}).TeamPlayers(1); n != 2 {
		t.Errorf("the bots' team has %d players, want 2", n)
	}
	g := a.m.modePlay.mode.Graph
	server, client := a.m.modePlay.mode.Inst.FindVar(expr.InstanceScope, 2076, false), view.Var(GameModeEntity, g, 2076)
	for _, b := range bs {
		has := func(v expr.Value) bool {
			list, _ := v.(expr.Array)
			return slices.ContainsFunc(list, func(e expr.Value) bool { id, ok := e.(expr.Entity); return ok && id.ID == b.body })
		}
		if server == nil || !has(server.Value()) {
			t.Errorf("the server's team 2 bodies (#2076) lack bot %08X", b.body)
		}
		if !has(client) {
			t.Errorf("the client's team 2 bodies (#2076) %v lack bot %08X", client, b.body)
		}
	}
	at := p.mover.Position
	for i, b := range bs {
		if _, err := a.m.TeleportBots(p, gamehost.BotWhich{Entity: b.entity}, [3]float64{at[0] + 3 + float64(i)*0.8, at[1], at[2] + 3}); err != nil {
			t.Fatal(err)
		}
	}
	a.run(0.5)
	if stateOn(a.m.modePlay.mode.Comp, 0x1A59, 41).Active {
		t.Fatal("the round ended before a freeze")
	}
	ftFreeze(t, a, p, bs[0])
	a.run(0.5)
	if stateOn(a.m.modePlay.mode.Comp, 0x1A59, 41).Active {
		t.Fatal("the round ended with one bot of two frozen")
	}
	// the last free bot: a hurt to 2% and icicles until it is frozen; the round's end (s41, then stage 4 with every body back
	// at full health) follows within a second
	if _, err := a.m.HurtBots(p, gamehost.BotWhich{Entity: bs[1].entity}, 0.02); err != nil {
		t.Fatal(err)
	}
	there := bs[1].mover.Position
	yaw, pitch, _ := toward(p, [3]float64{there[0], there[1] + 1.0, there[2]})
	a.press(p, 0, 0, 20, yaw, pitch)
	frozen, ended := false, false
	for k := 0; k < 12 && !ended; k++ {
		a.press(p, btnSecondary, 3, 10, yaw, pitch)
		frozen = frozen || ftIsFrozen(bs[1])
		ended = stateOn(a.m.modePlay.mode.Comp, 0x1A59, 41).Active || modeStage(a) == 4
	}
	if !frozen && !ended {
		t.Fatalf("the second bot never froze: hp %v", benchHealthOf(a, bs[1]))
	}
	if !ended {
		t.Errorf("both bots frozen and the round goes on (stage %d, s9 %v)", modeStage(a), stateOn(a.m.modePlay.mode.Comp, 0x1A59, 9).Active)
	}
}
