// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: a filler moved to another hero (the balance after a player's pick, a round's new body) playing on with its first hero's AI: a Winston
// become Zenyatta ran no Harmony graph (0x0BBB), one become Sombra none of her own four.
func TestAFillerMovedToAnotherHeroRunsItsAI(t *testing.T) {
	t.Parallel()
	a, bot := hurtFiller(t, true)
	for _, name := range []string{"Zenyatta", "Sombra", "Reinhardt"} {
		hero, ok := a.m.deps.Heroes.Get(heroNamed(t, name))
		if !ok {
			t.Fatalf("no %s", name)
		}
		mi := a.m.mindOf(bot)
		mi.pressUntil, mi.pressButtons, mi.combo = a.tick+1000, 0x4000, make([]comboStep, 1) // the old hero's
		a.m.switchHeroAt(bot, hero, &bot.spawn)
		if mi.pressUntil > a.tick || mi.combo != nil {
			t.Errorf("%s goes on with the press of the hero before", name)
		}
		for range 5 {
			a.step()
		}
		br := bot.bot.brain
		if br == nil || br.failed {
			t.Fatalf("%s has no AI", name)
		}
		graphs, _ := a.m.heroAIGraphs(bot)
		for _, g := range graphs {
			if br.script.Comp.Running(g) == nil {
				t.Errorf("%s: its AI graph %X does not run", name, g)
			}
		}
	}
	br := bot.bot.brain
	a.m.switchHeroAt(bot, bot.hero, &bot.spawn)
	a.step()
	if bot.bot.brain != br {
		t.Error("a respawn as the same hero makes another AI")
	}
}

// Catches: an ultimate pressed just before a filler changes hero judged on the new hero, which let its team spend a second one at once, and
// the new hero's abilities waiting for the times of the old one's.
func TestAFillersNewHeroOwesNothingToTheOldOnesPresses(t *testing.T) {
	t.Parallel()
	a, bot := hurtFiller(t, true)
	mi, sense := a.m.mindOf(bot), a.m.senseOf(bot.team)
	later := a.tick + 1000
	press := func() {
		mi.tried = triedPress{name: "ultimate", button: btnUltimate, at: a.tick + 1, ult: true} // no ability began before it (runs)
		mi.tacticAt, mi.castAt = map[string]int{"ultimate": later}, map[int]int{1: later}
		sense.ultSpent, sense.ultAt = true, a.tick
	}
	press()
	a.m.switchHeroAt(bot, bot.hero, &bot.spawn)
	if mi.tried.name == "" || mi.castAt[1] != later || mi.tacticAt["ultimate"] != later {
		t.Error("a new body of the same hero forgets when its abilities are due")
	}
	hero, ok := a.m.deps.Heroes.Get(heroNamed(t, "Zenyatta"))
	if !ok || hero.GUID == bot.hero.GUID {
		t.Fatal("no other hero")
	}
	press()
	a.m.switchHeroAt(bot, hero, &bot.spawn)
	if mi.castAt[1] == later || mi.tacticAt["ultimate"] == later {
		t.Error("the new hero waits for the old one's abilities")
	}
	if mi.tried.ult || !sense.ultSpent {
		t.Error("the old hero's ultimate is judged on the new one, who began none")
	}
}
