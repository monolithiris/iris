// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server"
)

// Catches: a death by another player not putting the killer's player entity in the dead body's component 51 field 50 (what
// STUConfigVarGetKiller answers the respawn graph 0xC8E n115), or the Mystery Heroes respawn stalling once n115 takes its true branch
// (0x669 to the controller instead of the spawn request 0x685): on Ilios, a player killed by the other comes back as a hero.
func TestADeathByAnotherCarriesTheKillersEntityAndStillRespawns(t *testing.T) {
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
	p, killer := players[0], players[1]
	for i := 0; i < 60*62 && !(p.hasBody && killer.hasBody && p.hero.GUID != 0); i++ {
		a.step()
	}
	if !p.hasBody || !killer.hasBody {
		t.Fatal("no bodies after a minute")
	}
	old := p.body
	t.Logf("hero before %X", p.hero.GUID)
	if !a.m.combat.Kill(p, killer) {
		t.Fatal("the kill was refused")
	}
	if got, dead, known := a.m.combat.KilledBy(old); got != killer.entity || !dead || !known {
		t.Fatalf("field 50 of the dead body: %08X dead=%v known=%v, want the killer's entity %08X", got, dead, known, killer.entity)
	}
	for i := 0; i < 60*62 && (!p.hasBody || p.body == old || p.hero.GUID == 0); i++ {
		a.step()
	}
	if !p.hasBody || p.body == old || p.hero.GUID == 0 {
		t.Fatalf("no new body of a hero a minute after a death by another (body %v %08X, hero %X)", p.hasBody, p.body, p.hero.GUID)
	}
	t.Logf("hero after %X", p.hero.GUID)
}
