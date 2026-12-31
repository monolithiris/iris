// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strings"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/nodes"
)

// Catches: a filler that holds a target and never shoots it. Ana's and Baptiste's AI took their ally slot for the attack slot, and
// Junkrat's ballistic aim was no engage state. (Sombra shot here before too: a map's navigation is what held her, driver's
// TestAControllersWorldAnswersWhatTheClientHasNoRecordFor.)
func TestFillersShootTheEnemyTheySee(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Ana", "Baptiste", "Junkrat", "Sombra"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			s, bot, enemy := pair(t, heroNamed(t, hero), [3]float64{0, 0, 9})
			bot.bot = &heroBot{fill: true, level: 3}
			at, foe := bot.mover.Position, enemy.mover.Position
			for range 8 * 62 {
				bot.mover.Relocate(at)
				enemy.mover.Relocate(foe)
				s.a.step()
				if br, c := bot.bot.brain, bot.lastCommand; br != nil && br.target == enemy.body && c != nil && c.Buttons&commands.Fire != 0 {
					return
				}
			}
			t.Fatalf("held target %X (enemy %X), no shot in 8 s", bot.bot.brain.target, enemy.body)
		})
	}
}

// Catches: a press that began no ability spending its tactic's wait, and the combo behind it playing on.
func TestAPressThatBeganNothingGivesItsTacticBack(t *testing.T) {
	t.Parallel()
	s, bot, _ := pair(t, heroNamed(t, "Doomfist"), [3]float64{0, 0, 9})
	m := s.a.m
	bot.bot = &heroBot{fill: true, level: 3}
	mi := m.mindOf(bot)
	runs := m.abilityRuns(bot, abilityOne)
	if runs < 0 {
		t.Fatal("no ability on Doomfist's first button")
	}
	try := func(before int) {
		mi.tacticAt = map[string]int{"uppercut": 1000}
		mi.combo = make([]comboStep, 1)
		mi.tried = triedPress{name: "uppercut", button: abilityOne, runs: before}
		m.checkPress(bot, mi, 100)
	}
	if try(runs); mi.tacticAt["uppercut"] != 100+missedRetry || mi.combo != nil {
		t.Fatalf("after a press that began nothing: again at %d, combo %v", mi.tacticAt["uppercut"], mi.combo)
	}
	if try(runs - 1); mi.tacticAt["uppercut"] != 1000 || mi.combo == nil {
		t.Fatalf("after a press that began the ability: again at %d, combo %v", mi.tacticAt["uppercut"], mi.combo)
	}
}

// Catches: an ability thrown at someone while the bot still turns to them.
func TestAPressAtSomeoneWaitsForTheAim(t *testing.T) {
	t.Parallel()
	s, bot, other := pair(t, heroNamed(t, "Ana"), [3]float64{0, 0, -9})
	m := s.a.m
	bot.bot = &heroBot{fill: true, level: 1}
	mi, skill := m.mindOf(bot), bot.bot.skill()
	bot.mover.Yaw = 0
	var c commands.Command
	if m.pressAt(bot, mi, &c, skill, abilityTwo, other, 0, m.tick); c.Buttons != 0 {
		t.Fatalf("pressed %X with its back to the target", c.Buttons)
	}
	bot.mover.Yaw = 0x8000
	for range aimWait - 1 {
		m.tick++
		bot.mover.Yaw = 0x8000
		if m.holdPress(bot, mi, &c, skill); c.Buttons == abilityTwo {
			return
		}
	}
	t.Fatal("facing the target it never pressed")
}

func TestAHeroFileNamesOnlyAbilityButtonsForItsGraph(t *testing.T) {
	t.Parallel()
	err := loadBotHeroes([]byte(`{"heroes": {"Ana": {"graph": ["fire"]}}}`))
	if err == nil || !strings.Contains(err.Error(), "graph button") {
		t.Fatalf("a graph that owns the fire button loaded: %v", err)
	}
}

// Catches: a press judged to have begun nothing while its ability runs on from an earlier press, which counts no new start: Sigma then
// pressed his barrier again every 1.6 s, and each second press called it back.
func TestAPressOfAnAbilityThatRunsIsNotGivenBack(t *testing.T) {
	t.Parallel()
	s, bot, _ := pair(t, heroNamed(t, "Sigma"), [3]float64{0, 0, 9})
	m := s.a.m
	for i := 0; ; i++ {
		if _, running := abilitiesOn(bot.bodyScript, commands.Secondary); running {
			break
		}
		if i == 60 {
			t.Fatal("Sigma's barrier never ran")
		}
		s.drive(0.016, actor{bot, steady(input{buttons: commands.Secondary})})
	}
	bot.bot = &heroBot{fill: true, level: 3}
	mi := m.mindOf(bot)
	mi.tacticAt = map[string]int{"barrier": 1000}
	mi.tried = triedPress{name: "barrier", button: commands.Secondary, runs: m.abilityRuns(bot, commands.Secondary)}
	if m.checkPress(bot, mi, 100); mi.tacticAt["barrier"] != 1000 {
		t.Fatalf("the barrier runs and its tactic may press again at %d", mi.tacticAt["barrier"])
	}
}

// Catches: an ability thrown with the bot's back to its target, which died while the bot still turned to it. A press at a dead
// teammate (Resurrect) goes on.
func TestAPressAtSomeoneWhoDiesIsDropped(t *testing.T) {
	t.Parallel()
	s, bot, other := pair(t, heroNamed(t, "Ana"), [3]float64{0, 0, -9})
	m := s.a.m
	m.scriptHealth(other.body, -1e6)
	s.drive(0.1, actor{other, steady(input{})})
	if !m.combat.IsDead(other) {
		t.Fatal("the target lives")
	}
	bot.bot = &heroBot{fill: true, level: 1}
	mi, skill := m.mindOf(bot), bot.bot.skill()
	bot.mover.Yaw = 0
	var c commands.Command
	if m.pressAt(bot, mi, &c, skill, abilityTwo, other, 0, m.tick); !m.pressAimStands(mi) || c.Buttons != 0 || mi.pressUntil <= m.tick {
		t.Fatalf("a press at a dead teammate behind it: buttons %X for %d ticks, want it to turn first", c.Buttons, mi.pressUntil-m.tick)
	}
	mi.pressDead = false // it was alive when the press began
	if m.holdPress(bot, mi, &c, skill); c.Buttons != 0 || mi.pressUntil > m.tick || mi.pressAim != nil {
		t.Fatalf("at a target that died it pressed %X, the press lasts %d ticks more", c.Buttons, mi.pressUntil-m.tick)
	}
}

// Catches: Ana's beam on a hurt ally, begun again as soon as it ends, holding back every cast of her AI's graphs, her turning away from
// that ally to cast a dart that is still on cooldown, and one of Lúcio's ultimate rules that no longer plays because his graph has the button.
func TestAHurtAllyHoldsBackNoOtherPlay(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ hero, play string }{{"Ana", "graph ability1"}, {"Lúcio", "beat"}} {
		t.Run(c.hero, func(t *testing.T) {
			t.Parallel()
			sizes := [2]int{2, 1}
			s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
				sceneHero{"Alpha", heroNamed(t, c.hero), 0}, sceneHero{"Ally", heroNamed(t, "Reinhardt"), 0}, sceneHero{"Bravo", heroNamed(t, "Soldier: 76"), 1})
			bot, ally, enemy, m := s.order[0], s.order[1], s.order[2], s.a.m
			bot.bot = &heroBot{fill: true, level: 3}
			s.placeFrom(ally, bot, [3]float64{4, 0, 7})
			s.placeFrom(enemy, bot, [3]float64{0, 0, 9})
			at := [3][3]float64{bot.mover.Position, ally.mover.Position, enemy.mover.Position}
			low := func(p *Player) {
				v := m.combat.Vitals(p.body)
				m.scriptHealth(p.body, 0.4*v.MostTotal()-v.Total())
			}
			mi, ticks, darts := m.mindOf(bot), castEvery, 0
			if c.hero == "Ana" {
				ticks = 2*castEvery + 200 // a second try at the dart would come in its cooldown of 12 s
			}
			for i := range ticks + 100 {
				if i == 100 { // she heals by now
					mi.castAt, mi.pressed, darts = nil, nil, m.abilityRuns(bot, abilityOne)
					for _, inst := range bot.bodyScript.Comp.Instances() {
						for _, st := range inst.States() {
							if a, ok := st.H.(*nodes.Ability); ok {
								a.ClearCooldown()
							}
						}
					}
				}
				if low(ally); c.hero == "Lúcio" {
					low(bot)
					bot.bodyScript.SetUltCharge(bot.bodyScript.UltCost())
				}
				if i%62 == 0 {
					m.scriptHealth(enemy.body, 1e6)
				}
				for j, p := range s.order {
					p.mover.Relocate(at[j])
				}
				s.a.step()
			}
			if mi.pressed[c.play] == 0 {
				t.Errorf("no %q in %d ticks: %v", c.play, ticks, mi.pressed)
			}
			if began := m.abilityRuns(bot, abilityOne) - darts; c.hero == "Ana" && mi.pressed[c.play] > began {
				t.Errorf("she aimed %d darts and threw %d", mi.pressed[c.play], began)
			}
			if c.hero == "Ana" && mi.pressed["heal"] < 10 {
				t.Errorf("she hardly heals: %v", mi.pressed)
			}
		})
	}
}
