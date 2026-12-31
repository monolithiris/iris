// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
)

// Mystery Heroes (queue card 0x063...2) gives each player a random hero at every spawn, with no hero select: its premade rulesets
// (0x0FD...40/41/42/43, one per mode) set Respawn As Random Hero 0x228F true, and the controller graph 0xC90 does the rest
// (n97 reads the ruleset's 0x228F -> n98 holds 0x710 to itself -> n48 ... n141 sets RandomHero 0x304A from the hero pool with
// randomInt; the hero to play, 0x30DF, falls back to it with no pick). On Ilios (Control 0x...17, ruleset 0x0FD...41): no pick
// is made, the player comes as a hero of the pool, and two deaths bring a body of a pool hero each time.
func TestMysteryHeroesGivesARandomHeroAtEverySpawnWithoutAPick(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	const mysteryHeroes = guidname.CardMysteryHeroes
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}, acked: map[*Player]int{}}
	d := *deps
	d.Log = parentRuleLog{t}
	a.m = New(&d, game, mysteryHeroes, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	players := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
	for _, p := range players {
		a.spawn(p)
	}
	p := players[0]
	waitBody := func(what string, old uint32) {
		t.Helper()
		for i := 0; i < 60*62 && (!p.hasBody || p.body == old || p.hero.GUID == 0); i++ {
			a.step()
		}
		if !p.hasBody || p.body == old || p.hero.GUID == 0 {
			t.Fatalf("%s: no new body of a hero after a minute without a pick (body %v %08X, hero %X)", what, p.hasBody, p.body, p.hero.GUID)
		}
		if !(controllerFacts{m: a.m}).CanUse(p.entity, p.hero.GUID) {
			t.Errorf("%s: hero %X is not one of the pool", what, p.hero.GUID)
		}
		t.Logf("%s: hero %X", what, p.hero.GUID)
	}
	waitBody("first spawn", 0)
	for i := 1; i <= 2; i++ {
		old := p.body
		if err := a.m.KillSelf(p); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 62 && p.hasBody && p.body == old; j++ {
			a.step()
		}
		waitBody("respawn", old)
	}
}
