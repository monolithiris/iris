// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

func TestDeathmatchScoreboardNamesItsRowProxies(t *testing.T) {
	t.Parallel()
	a, players := deathmatchBench(t, 2, nil)
	views := []*clientview.Client{viewOf(t, a, players[0]), viewOf(t, a, players[1])}
	ackMode(a, map[*Player]int{}, players...)
	a.run(1)
	for i, view := range views {
		hud := view.Instance(GameModeEntity, 0xF75)
		if hud == 0 {
			t.Fatalf("player %d received no Deathmatch HUD", i)
		}
		var hits []any
		for _, applied := range view.Entity(GameModeEntity).Applied {
			if inst := applied.Frame.Instances[hud]; inst != nil {
				if rows, ok := inst.States[26]; ok && rows.Active {
					hits, _ = rows.Payload["hits"].([]any)
				}
			}
		}
		if len(hits) != len(players) {
			t.Fatalf("player %d received %d row references, want %d", i, len(hits), len(players))
		}
		body := view.Entity(GameModeEntity).Body
		ranked, _ := body.Vars[[2]int{0, 11306}].(expr.Array)
		if len(ranked) != len(hits) {
			t.Fatalf("player %d received %d ranked players for %d rows", i, len(ranked), len(hits))
		}
		seen := map[int]bool{}
		for index, hit := range hits {
			row, ok := hit.([]any)
			if !ok || len(row) != 6 || expr.Int(row[0]) != index || uint32(expr.Int(row[1])) != GameModeEntity || row[3] != index {
				t.Fatalf("player %d received invalid row %d: %v", i, index, hit)
			}
			id := expr.Int(row[2])
			record := body.Records[id]
			proxy := record.IndexProxy
			if seen[id] || record.Graph != 0xF75 || proxy == nil || proxy.Section != 273 ||
				proxy.Entity != GameModeEntity || proxy.Instance != hud || proxy.State != 26 {
				t.Fatalf("player %d row %d has invalid descriptor %d: %+v, proxy %+v", i, index, id, record, proxy)
			}
			seen[id] = true
			if !body.States[[2]int{id, 59}] { // n98 begins the row's client presenter.
				t.Fatalf("player %d row %d has no active presenter controller", i, index)
			}
			if got, want := expr.ToEntity(body.Vars[[2]int{id, 3179}]), expr.ToEntity(ranked[index]); got == 0 || got != want {
				t.Fatalf("player %d row %d targets %08X, want ranked player %08X", i, index, got, want)
			}
		}
	}
}

// s194: Deathmatch started with the top HUD twice (timer 0xF75 n29 and the 0x4BFA leader row twice, live 2026-11-09, one player
// alone). Each client holds one whole HUD graph. The row descriptors carry their section number.
func TestS194DeathmatchClientsHoldOneHUDGraph(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 1, nil)
	views := map[string]func() map[int]int{}
	first := viewOf(t, a, ps[0])
	views["the first player"] = func() map[int]int { return clientGraphCounts(first, GameModeEntity) }
	seen := map[*Player]int{}
	check := func(when string, players ...*Player) {
		t.Helper()
		ackMode(a, seen, players...)
		a.run(1)
		for name, counts := range views {
			got := counts()
			if got[0xF75] != 1 {
				t.Errorf("%s: %s's client holds graph F75 %d times on the mode entity, want 1 (%v)", when, name, got[0xF75], got)
			}
		}
	}
	check("alone", ps...)
	if _, err := a.m.SpawnBot(ps[0], guidname.HeroSoldier76, gamehost.BotOptions{Passive: true}); err != nil {
		t.Fatalf("spawn bot: %v", err)
	}
	a.run(3)
	check("after a hero bot", ps...)
	j := a.join(9, "J", 0)
	jv := viewOf(t, a, j)
	views["the joiner"] = func() map[int]int { return clientGraphCounts(jv, GameModeEntity) }
	a.spawn(j)
	a.pick(j, strikeHero)
	a.run(4)
	check("after a player", append(ps, j)...)
	sections := 0
	for _, inst := range a.m.modePlay.mode.Comp.Instances() {
		if inst.Graph.Index == 0xF75 && inst.Section != 0 {
			sections++
		}
	}
	if sections != 3 {
		t.Errorf("the server runs %d 0xF75 sections, want one a listed player (3: the two players and the hero bot, s199)", sections)
	}
}
