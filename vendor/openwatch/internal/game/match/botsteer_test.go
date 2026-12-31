// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"strings"
	"testing"

	"openwatch/internal/game/commands"
)

// Catches: Meteor Strike landing where Doomfist rose and a RIP-Tire that stands still, as nothing steered them; and another of the hero's
// tactics ending the steering while it lasts.
func TestAFillerSteersItsUltimateAtTheNearestEnemy(t *testing.T) {
	t.Parallel()
	s, bot, enemy := pair(t, heroNamed(t, "Doomfist"), [3]float64{9, 0, 0})
	m := s.a.m
	bot.bot = &heroBot{fill: true, level: 3}
	for range 2 * 62 { // the round's start holds a filler's buttons
		s.a.step()
	}
	mi := m.mindOf(bot)
	mi.combo = nil
	at := bot.mover.Position
	mi.tried = triedPress{name: "meteor", button: ultimateButton, runs: m.abilityRuns(bot, ultimateButton)}
	if mi.tried.runs < 0 {
		t.Fatal("no ability on Doomfist's ultimate button")
	}
	how := &steering{press: commands.Fire, within: 2, most: 100}
	m.startSteer(bot, mi, how, m.tick)

	c := commands.Command{Buttons: abilityOne}
	if m.steer(bot, &c, m.tick); c.Buttons != abilityOne || c.Forward != 0 {
		t.Fatalf("it steers before the ability began: %+v", c)
	}
	bot.bodyScript.SetUltCharge(bot.bodyScript.UltCost())
	mi.pressButtons, mi.pressHold, mi.pressAgain, mi.pressUntil = ultimateButton, tacticTap, m.tick, m.tick+aimWait
	for before := mi.steerRuns; m.abilityRuns(bot, ultimateButton) == before; {
		if s.a.step(); m.tick > mi.pressAgain+aimWait {
			t.Fatal("Meteor Strike did not begin")
		}
	}
	mi.steer, mi.pressUntil = how, 0
	bot.mover.Relocate(at)
	if m.steer(bot, &c, m.tick); mi.steer == nil {
		t.Fatal("the steering ended as the ability began")
	}
	way := [2]float64{enemy.mover.Position[0] - at[0], enemy.mover.Position[2] - at[2]}
	if off := math.Abs(float64(wrapYaw(c.Yaw - wayYaw(way[0], way[1])))); off > 1 || c.Forward != 127 || c.Buttons != 0 {
		t.Fatalf("yaw off by %v, forward %d, buttons %X", off, c.Forward, c.Buttons)
	}
	mi.nextTactic, mi.tacticAt = 0, nil
	if m.runTactics(bot, &commands.Command{}, m.tick); mi.steer != how {
		t.Fatal("a tactic ended the steering")
	}
	pressed := false
	bot.mover.Relocate(enemy.mover.Position)
	for i := range tacticTap + pressGap {
		c = commands.Command{}
		m.steer(bot, &c, m.tick+i)
		pressed = pressed || c.Buttons == commands.Fire
	}
	if !pressed {
		t.Fatal("over the enemy it does not press")
	}
	if m.steer(bot, &c, m.tick+how.most+1); mi.steer != nil {
		t.Fatal("it steers for ever")
	}
}

// Catches: Junkrat's AI throwing a mine while he steers his RIP-Tire, whose press held the tire still for 1.5 s.
func TestAFillerThatSteersCastsNothingElse(t *testing.T) {
	t.Parallel()
	s, bot, enemy := pair(t, heroNamed(t, "Junkrat"), [3]float64{0, 0, 9})
	m := s.a.m
	bot.bot = &heroBot{fill: true, level: 3}
	at, foe := bot.mover.Position, enemy.mover.Position
	mi := m.mindOf(bot)
	how := &steering{press: commands.Fire, within: 2, most: 1000}
	casts := func(ticks int, steers bool) int {
		before := mi.pressed["graph ability1"]
		for i := range ticks {
			if i%62 == 0 {
				m.scriptHealth(enemy.body, 1e6)
			}
			if steers {
				mi.steer, mi.steerRuns, mi.steerUntil = how, -1, m.tick+100
			}
			bot.mover.Relocate(at)
			enemy.mover.Relocate(foe)
			s.a.step()
		}
		return mi.pressed["graph ability1"] - before
	}
	if casts(castEvery+100, false) == 0 {
		t.Fatal("his AI throws no mine at all")
	}
	if n := casts(castEvery+100, true); n != 0 {
		t.Errorf("he threw %d mines while he steered", n)
	}
	if casts(castEvery+100, false) == 0 {
		t.Error("he throws no mine after it")
	}
}

func TestAHeroFilesSteerNamesAButtonAndItsReach(t *testing.T) {
	t.Parallel()
	err := loadBotHeroes([]byte(`{"heroes": {"Junkrat": {"tactics": [{"name": "tire", "button": "ultimate", "when": ["inFight"], "steer": {"press": "fire"}}]}}}`))
	if err == nil || !strings.Contains(err.Error(), "steer") {
		t.Fatalf("a steer with no reach loaded: %v", err)
	}
}

// Catches: a filler with a new body still steering for the ultimate of its old one, which counts as running, until the time limit.
func TestAFillerWithANewBodySteersNoMore(t *testing.T) {
	t.Parallel()
	s, bot, _ := pair(t, heroNamed(t, "Doomfist"), [3]float64{0, 0, 9})
	m := s.a.m
	bot.bot = &heroBot{fill: true, level: 3}
	mi := m.mindOf(bot)
	mi.tried = triedPress{button: ultimateButton, runs: m.abilityRuns(bot, ultimateButton)}
	m.startSteer(bot, mi, &steering{press: commands.Fire, within: 2, most: 1000}, m.tick)
	var c commands.Command
	if m.steer(bot, &c, m.tick); mi.steer == nil {
		t.Fatal("it does not steer")
	}
	m.switchHero(bot, bot.hero)
	m.botScript(bot)
	if m.steer(bot, &c, m.tick); mi.steer != nil {
		t.Error("it steers on with its new body")
	}
}
