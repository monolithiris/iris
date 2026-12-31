// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

// Catches: a Play vs AI filler whose hero's body names no AI (Brigitte: her gameplay entity has no m_aiController) getting no
// controller, so never taking a target or pressing a button: she only walked to her post (every IDLE trace of hers in the
// all-map run of 2026-11-05 said "no brain"). Asserts a support filler made Brigitte runs the hero AI every other hero does
// (heroAI) and, on Gibraltar, closes with a foe, swings while it is visible and within her flail's reach, and deals damage.
func TestAVsAIBrigitteFillerHasTheHeroAIAndFights(t *testing.T) {
	inlineOffTick = true // the fillers' way searches answer on the tick that asked: the same match every run, whatever the load
	t.Cleanup(func() { inlineOffTick = false })
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{6, 6})
	if !ok {
		t.Skip("no Gibraltar")
	}
	var brigitte catalog.GameHero
	for _, h := range deps.Heroes.All() {
		if h.Name == "Brigitte" {
			brigitte = h
		}
	}
	if brigitte.GUID == 0 {
		t.Skip("no Brigitte")
	}
	game.AI, game.Fill = []catalog.AITeam{{Team: 1, Level: 3}}, true
	game.Roles = map[string]int{"Tank": 2, "Damage": 2, "Support": 2}
	a := newBenchWith(t, game, serverOnly(nil))
	p := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(p)
	a.pick(p, strikeHero)
	var brig *Player
	for i := 0; i < 62*10 && brig == nil; i++ {
		a.step()
		for _, b := range botsOf(a.m, 1) {
			if b.hasBody && b.hero.Role == "Support" && b.hero.Name != "Brigitte" {
				a.m.switchHero(b, brigitte)
				if br := b.bot.brain; br != nil && br.script != nil {
					br.script.Retire()
				}
				b.bot.brain = nil
				brig = b
				break
			}
		}
	}
	if brig == nil {
		t.Fatal("no support filler on team 1")
	}
	if body := a.m.deps.Graphs.Bodies()[brig.ownBodyGUID()]; body.AI != 0 {
		t.Logf("Brigitte's body names AI %X: the fallback is not what this test exercises", body.AI)
	}
	targeted, swinging, closing, visible, inReach := 0, 0, 0, 0, 0
	others := map[string]int{} // the ticks each other filler of her team held a target: whether a fight came at all
	for i := 0; i < 62*120; i++ {
		a.step()
		for _, b := range botsOf(a.m, 1) {
			if b != brig && b.bot.brain != nil && b.bot.brain.target != 0 {
				others[b.name]++
			}
		}
		br := brig.bot.brain
		if br == nil || br.failed {
			continue
		}
		if br.target != 0 {
			targeted++
			if _, closes := a.m.closesIn(brig); closes {
				closing++
			}
			seen := a.m.mindOf(brig).visible
			if seen {
				visible++
			}
			if facts, ok := (searchWorld{a.m}).Facts(br.target); ok && seen && flat(brig.mover.Position, facts.Position) <= meleeReach {
				inReach++
				if c := brig.lastCommand; c != nil && c.Buttons&commands.Fire != 0 {
					swinging++
				}
			}
		}
	}
	br := brig.bot.brain
	if br == nil || br.failed || br.script == nil {
		t.Fatalf("Brigitte has no AI controller (brain %v)", br)
	}
	graphs, _ := a.m.heroAIGraphs(brig)
	damage := brig.stats.Value(guidname.StatHeroDamage)
	t.Logf("Brigitte: AI graphs %X, target on %d ticks (seen %d, closing %d, visible in reach %d), primary on %d in reach, hero damage %g",
		graphs, targeted, visible, closing, inReach, swinging, damage)
	if len(others) == 0 {
		t.Skip("no filler of her team met a foe in 120 s: nothing to fight")
	}
	if closing == 0 || inReach == 0 || swinging*5 < inReach || damage <= 0 {
		t.Errorf("Brigitte closed on %d ticks and dealt %g damage, with primary on %d of %d visible ticks in reach", closing, damage, swinging, inReach)
	}
}
