// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/stu/stuname"
)

// knockBotScene is one hero on the Practice Range with a standing red training bot gap metres ahead of its aim (+z).
func knockBotScene(t *testing.T, hero string, gap float64, tune func(*Deps)) (*bench, *Player, *bots.Bot, uint32) {
	t.Helper()
	a := newBenchWith(t, practice([2]int{1, 0}), tune)
	p := a.join(1, "Alpha", 0)
	a.spawn(p)
	a.pick(p, heroNamed(t, hero))
	a.run(1)
	var bot *bots.Bot
	for _, b := range a.m.bots {
		if b.Team != 0 && !b.Dead && b.Health > 0 && !b.Shooter() && !b.Walking() {
			bot = b
			break
		}
	}
	if bot == nil {
		t.Skip("the Practice Range has no standing red bot")
	}
	at := bot.Position
	p.mover.Relocate([3]float64{at[0], at[1], at[2] - gap})
	a.run(0.5) // the start cooldowns
	// the bench's commands step a Range player's mover while it waits (bench.rangeFiller, s177c), so the hero would start the
	// case fallen to the bench's floor (y 1) under the bot's spot (y 2): put it back where the case starts
	p.mover.Relocate([3]float64{at[0], at[1], at[2] - gap})
	return a, p, bot, uint32(a.tick)
}

// knockBot (wallTest: the bot's 0xD07 reached its wall test n43, behind n59 STUConfigVarGetEntityKnockbackScalar() > 0) holds
// buttons for held ticks (aim +z, level), then runs rest ticks more, and gives how far the bot went along +z at most and the
// health it lost.
func knockBot(t *testing.T, hero string, gap float64, buttons, held, rest int) (travelled, lost float64, wallTest bool) {
	t.Helper()
	return knockBotWith(t, hero, gap, buttons, held, rest, nil)
}

// knockBotWith is knockBot with the bench's deps tuned (a collision library with a wall).
func knockBotWith(t *testing.T, hero string, gap float64, buttons, held, rest int, tune func(*Deps)) (travelled, lost float64, wallTest bool) {
	t.Helper()
	a, p, b, frame := knockBotScene(t, hero, gap, tune)
	vitals := func() float64 {
		pools, _ := a.m.bodyPools(b.Entity)
		return pools.Now[0] + pools.Now[1] + pools.Now[2]
	}
	from, health := b.Position, vitals()
	for i := 0; i < held+rest; i++ {
		frame++
		pressed := 0
		if i < held {
			pressed = buttons
		}
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: pressed, Subframe: commands.NoSubframe}})
		a.run(0.016)
		travelled = math.Max(travelled, b.Position[2]-from[2])
		health = math.Max(health, vitals()) // the bot's vitals come with its first ticks
		if g := a.m.guns[b]; g != nil && g.script != nil {
			for _, inst := range g.script.Comp.Instances() {
				for _, st := range inst.States() {
					if inst.Graph.Index == punchGraph && st.Active && st.Node.Pos == 43 {
						wallTest = true
					}
				}
			}
		}
	}
	return travelled, health - vitals(), wallTest
}

// Rocket Punch's struck body (0xD07, running in the bot's statescript) throws and tests for a wall on STUConfigVarGetEntityKnockbackScalar() > 0
// (n66 -> n58, n59 -> n43). The bot's statescript had no answer for it (only a player's body had, rp1): null, so neither branch
// ran. answers any entity (1.0 without a mover's own scale). OPEN (rp2): the throw n58 (STUStatescriptActionMovementMod) still finds no
// mover in the bot's world (no Movement, no Pushes), so the bot is not yet carried; the punch's impact lands.
func TestARocketPunchOnATrainingBotTakesTheKnockbackBranches(t *testing.T) {
	t.Parallel()
	_, lost, wallTest := knockBot(t, "Doomfist", 2, btnSecondary, punchHold, 60)
	if lost < punchImpact {
		t.Fatalf("the punch never met the bot (lost %.1f)", lost)
	}
	if !wallTest {
		t.Fatal("the punched bot's 0xD07 never reached its wall test n43: " + stuname.STUConfigVarGetEntityKnockbackScalar + " unanswered")
	}
}

// The punch's throw n58 (STUStatescriptActionMovementMod, a movement action) runs in the bot's statescript: the bot's world now has its movement
// state and takes the entries (hangBotPushes onto its flight's mover), so the bot is thrown as a player is (rp1: ~11 m at
// 30 m/s). Before rp3 the entries were dropped ("no mover to push") and the bot stood.
func TestARocketPunchThrowsATrainingBot(t *testing.T) {
	t.Parallel()
	travelled, lost, _ := knockBot(t, "Doomfist", 2, btnSecondary, punchHold, 60)
	if lost != punchImpact || travelled < 5 {
		t.Fatalf("the punched bot lost %.1f and went %.2f m: want the impact %.0f alone and a throw (n58)", lost, travelled, punchImpact)
	}
}

// A punched bot thrown into a wall 2 m behind it takes the wall slam (n43 -> n16 -> n17) and stops at the wall: 100 + 150,
// capped by the training bot's 200 health (it dies at the wall).
const botHealth = 200.0 // a training bot's health pools

func TestARocketPunchSlamsATrainingBotIntoAWall(t *testing.T) {
	t.Parallel()
	_, _, b, _ := knockBotScene(t, "Doomfist", 2, nil) // where the bot stands (the wall's place is absolute)
	at := b.Position
	tune := func(d *Deps) {
		d.Collision = solidLibrary(t, practice([2]int{1, 0}), wallPlane([3]float64{at[0], at[1], at[2] + 2}, 0))
	}
	travelled, lost, wallTest := knockBotWith(t, "Doomfist", 2, btnSecondary, punchHold, 60, tune)
	if lost != math.Min(punchImpact+punchWallSlam, botHealth) || travelled > 2 || !wallTest {
		t.Fatalf("2 m before a wall the bot lost %.1f, went %.2f m (wall test %v): want %.0f + %.0f and stopped at the wall", lost, travelled, wallTest, punchImpact, punchWallSlam)
	}
}

// Lúcio's Soundwave (secondary) pushes a training bot in front of him.
func TestLucioSoundwaveThrowsATrainingBot(t *testing.T) {
	t.Parallel()
	travelled, lost, _ := knockBot(t, "Lúcio", 2, btnSecondary, 1, 90)
	if travelled < 2 {
		t.Fatalf("the booped bot went %.2f m (lost %.1f): not pushed", travelled, lost)
	}
}
