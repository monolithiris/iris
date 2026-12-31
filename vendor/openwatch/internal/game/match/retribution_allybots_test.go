// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

// livingVar is 0x100B's vG8892, the living team-0 bodies (n18 StateFindEntities); empty, n19 loses the mission (n131, reason 1).
const livingVar = 8892

// Retribution Hard with one player and three fighting ally hero bots put in at the start of play (the admin bot command, ally):
// the bots are in the mode's living list, so the player's down is no instant loss; a bot standing by the downed player revives him
// (0x125E's reviver search takes any team-0 player body); and the bots fight the Talon units.
// Catches: ally bots missing from vG8892, a down with ally bots alive ending the mission, a bot by the body not reviving it, ally bots
// that never hurt a unit.
func TestARetributionHardSoloWithThreeAllyBots(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	a, p := collisionBench(t, guidname.CardRetributionStoryHard)
	a.placeBreach(p)
	p.mover.Relocate(p.mover.Position) // off the object he spawned on, which has him back in each of his commands
	var bots []*Player
	for i, hero := range archives.StoryHeroes {
		if hero == p.hero.GUID || len(bots) == 3 {
			continue
		}
		info, err := a.m.SpawnBot(p, hero, gamehost.BotOptions{Team: gamehost.BotSelf, Place: &gamehost.BotPlace{Ahead: 2, Right: float64(i) - 1.5}})
		if err != nil {
			t.Fatalf("ally bot %X: %v", hero, err)
		}
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				bots = append(bots, b)
			}
		}
	}
	for end := a.now + 10; a.now < end && !allBodied(bots); {
		a.live(0.1, p)
	}
	if len(bots) != 3 || !allBodied(bots) {
		t.Fatalf("%d ally bots with bodies", len(bots))
	}
	a.live(4, p)
	living := func() []uint32 {
		if v := a.m.mode.Comp.EntityVar(livingVar, false); v != nil {
			return expr.Entities(v.Value())
		}
		return nil
	}
	in := func(list []uint32, e uint32) bool {
		for _, x := range list {
			if x == e {
				return true
			}
		}
		return false
	}
	l := living()
	t.Logf("vG8892 %X; player body %X; bots %X %X %X", l, p.body, bots[0].body, bots[1].body, bots[2].body)
	for _, b := range bots {
		if !in(l, b.body) {
			t.Errorf("ally bot %s (%X) is not in the living list vG8892 %X", b.name, b.body, l)
		}
	}

	// the fight: the waves come on their own; the player is kept alive, the bots are not
	for end := a.now + 90; a.now < end && !a.m.over(); {
		a.combatHeal(p)
		a.live(0.25, p)
	}
	dealt, blows, alive := 0.0, 0.0, 0
	for _, b := range bots {
		dealt += b.Stats().Value(guidname.StatAllDamage)
		blows += b.Stats().Value(guidname.StatFinalBlows)
		if !b.gone && b.hasBody && !a.m.combat.IsDead(b) {
			alive++
		}
		t.Logf("bot %s: damage %v, final blows %v, dead %v, gone %v", b.name, b.Stats().Value(guidname.StatAllDamage), b.Stats().Value(guidname.StatFinalBlows), a.m.combat.IsDead(b), b.gone)
	}
	t.Logf("after 90 s: units %d, over %v, bots alive %d, player damage taken %v", livingUnits(a), a.m.over(), alive, p.Stats().Value(guidname.StatDamageTaken))
	if dealt == 0 {
		t.Errorf("the ally bots dealt no damage in 90 s of the mission")
	}
	if a.m.over() {
		t.Fatalf("the mission ended in the fight with the player kept alive")
	}
	if alive == 0 {
		t.Fatalf("no ally bot is alive after the fight: the down cannot be tried")
	}

	// the down: with a living bot the mission goes on; a bot by the body revives it
	var helper *Player
	for _, b := range bots {
		if !b.gone && b.hasBody && !a.m.combat.IsDead(b) {
			helper = b
			break
		}
	}
	f := p.feet()
	a.m.combat.Kill(p, nil)
	a.live(2, p)
	if !a.m.combat.IsDead(p) {
		t.Fatal("the player is not down after the kill")
	}
	if a.m.over() {
		t.Fatalf("the mission ended at the player's down with ally bots alive (vG8892 %X)", living())
	}
	for end := a.now + 15; a.now < end && a.m.combat.IsDead(p) && !a.m.over(); {
		for _, b := range bots {
			a.combatHeal(b)
		}
		helper.mover.Relocate([3]float64{f[0] + 1, f[1], f[2]}) // off what it stands on, which would carry it back
		helper.mover.Velocity = [3]float64{}
		a.live(0.1, p)
	}
	if a.m.combat.IsDead(p) {
		t.Errorf("a bot 1 m from the downed player did not revive him in 15 s: revive %v of %v, over %v", p.bodyScript.Comp.EntityVar(reviveProgress, false),
			p.bodyScript.Comp.EntityVar(reviveNeeded, false), a.m.over())
	}
}
