// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Freezethaw Elimination (mode 0x46, graph 0x1A59, card 0x98) on Ecopoint, 2 per team: every player picks the same hero, so the
// second of each team has its pick refused and the controller gives it a hero without a lock (0C90 n49 -> n54 0x6FE -> n38 ->
// n270 / n40 v940). Its hero select (288B v2438, RemoteSyncVar to the client) closes only by n183 (!CanSelectHero && !#2114), and
// Ecopoint's rooms serve no team here, so the in-spawn-room byte must be 0 once the players have control (Match.roomlessInPlay).
// Live 2026-11-21 20:36:22 the byte stayed 1: the client sat on the hero select through stage 3 and took no movement.
func TestFreezethawsHeroSelectClosesWhenTheRoundPlays(t *testing.T) {
	t.Parallel()
	const freezethaw, card = 0x0230000000000046, 0x98
	game, ok := testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, freezethaw, "", false, []int{2, 2})
	if !ok {
		if game, ok = testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, freezethaw, "", false, []int{2, 2}); !ok {
			t.Skip("no Freezethaw data")
		}
	}
	a := newBenchCard(t, game, card, nil)
	var ps []*Player
	var views []*clientview.Client
	for i := 0; i < 4; i++ {
		p := a.add(gamehost.PlayerSpec{Account: uint64(i + 1), Name: string(rune('A' + i)), Team: i % 2})
		box := &testBox{clock: &a.tick, stock: stockChecker(a.t, a.m.deps.Graphs), mapGUID: a.m.maps.MapGUID, t: a.t}
		p.Attach(box)
		a.boxes[p] = box
		ps = append(ps, p)
		views = append(views, viewOf(t, a, p))
		a.ackDelay(p, 2, nil)
		a.spawn(p)
		a.pick(p, strikeHero)
	}
	for sec := 0; sec < 90 && !a.m.controlReleased(); sec++ {
		a.run(1)
	}
	if !a.m.controlReleased() {
		t.Fatalf("no control after 90 s (stage %d)", modeStage(a))
	}
	a.run(1)
	for i, p := range ps {
		if !p.hasBody {
			t.Errorf("%s has no body in the round", p.name)
			continue
		}
		if server, client := screenOn(views[i], p); server || client {
			t.Errorf("%s (team %d, %s) has the hero select up in the round: server %v client %v", p.name, p.team, p.hero.Name, server, client)
		}
	}
}
