// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// heroBotKnockScene is knockBotScene with a passive hero bot (a *Player, Tracer) as the target instead of the Practice
// Range's training bot: the bot stands where the training bot stood, 12 m to the side so the two never meet, and the hero
// stands gap metres in front of it, aiming +z as in the survey.
func heroBotKnockScene(t *testing.T, c knockCase) (*bench, *Player, *Player, uint32) {
	t.Helper()
	hero, gap := c.hero, c.gap
	a, p, trainer, _ := knockBotScene(t, hero, gap, knockTune(t, c))
	at := [3]float64{trainer.Position[0] + 12, trainer.Position[1], trainer.Position[2]}
	info, err := a.m.SpawnBot(p, guidname.HeroTracer, gamehost.BotOptions{Passive: true, Place: &gamehost.BotPlace{At: &at}})
	if err != nil {
		t.Fatalf("spawn bot: %v", err)
	}
	var bot *Player
	for i := 0; i < 30*62 && (bot == nil || !bot.hasBody); i++ {
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				bot = b
			}
		}
		a.run(0.016)
	}
	if bot == nil || !bot.hasBody {
		t.Fatal("the hero bot has no body")
	}
	a.run(0.5)
	b := bot.mover.Position
	p.mover.Relocate([3]float64{b[0], b[1], b[2] - gap})
	// as knockBotScene: the bench's commands step the hero while it waits (bench.rangeFiller), so it falls from the bot's spot
	// (y 2) to the bench floor (y 1); it must have landed before it is put back, or its graphs still hold it in the air (Doomfist's
	// 0x0B27 n16 takes e#417 and runs the air slam's aim n15, and the ground slam the case presses never starts: s177g)
	a.run(0.5)
	p.mover.Relocate([3]float64{b[0], b[1], b[2] - gap})
	raiseHero(a, p, c)
	return a, p, bot, uint32(a.tick)
}

// runHeroBotKnockCase is runKnockCase against the hero bot (movement only: health is the training bot survey's).
func runHeroBotKnockCase(t *testing.T, c knockCase) knockOutcome {
	t.Helper()
	a, p, bot, frame := heroBotKnockScene(t, c)
	if c.ult {
		if _, err := a.m.FillUltimate(p, 1); err != nil {
			t.Fatalf("%s: fill ultimate: %v", c.hero, err)
		}
	}
	from := bot.mover.Position
	pitch := knockAim(c, eyeOf(p)[1], bot.mover.Position[1]+volumesMiddle((arena{a.m}).BodyVolumes(bot.body, bot.bodyGUID())))
	var o knockOutcome
	for _, s := range c.steps {
		for i := 0; i < s.ticks; i++ {
			frame++
			command := knockCommand(frame, s)
			command.Pitch = pitch
			p.TakeCommands([]commands.Command{command})
			a.run(0.016)
			q := bot.mover.Position
			d := [3]float64{q[0] - from[0], q[1] - from[1], q[2] - from[2]}
			o.away = math.Max(o.away, d[2])
			o.toward = math.Max(o.toward, -d[2])
			o.up = math.Max(o.up, d[1])
			o.planar = math.Max(o.planar, math.Hypot(d[0], d[2]))
		}
	}
	return o
}

// knockAim is a survey row's pitch at a target's middle, from the eye's height: 0, level, but for Graviton Surge. It flies level from
// the eye over a short hero's head (Zarya's at 3.86 m past Tracer's 3.55 m top, under its 0.2 m radius), where the taller training
// bot caught it high: both are aimed at the model's middle, as a client's crosshair is, so its pull is measured on a like burst.
func knockAim(c knockCase, eye, middle float64) int {
	if c.ability != "Graviton Surge" {
		return 0
	}
	return int(math.Round(math.Atan2(eye-middle, float64(c.gap)) / (2 * math.Pi) * 65536))
}

// volumesMiddle is the height over its feet of the middle of a body's hit volumes.
func volumesMiddle(volumes []combat.Volume) float64 {
	low, high := math.Inf(1), math.Inf(-1)
	for _, v := range volumes {
		low, high = min(low, v.A[1]-v.Radius, v.B[1]-v.Radius), max(high, v.A[1]+v.Radius, v.B[1]+v.Radius)
	}
	return (low + high) / 2
}

// Catches (df8): Seismic Slam left a hero bot where it stood (pull 0.05 m vs 2.15 m on a training bot). The slam's damage applies
// the aura 0xB4F on the target, whose n3 (STUStatescriptActionMovementMod: STUStatescriptActionMovementModOp_Set_Float caps 2 and 1 set 0) hangs at its entry; the aura instance
// ran only in the bot's own frame after its mover had taken the push, so the caps zeroed the pull a frame later. The client
// creates and starts every instance new in the sync at once, so the aura's caps fold on
// the frame the push lands on. Every survey knock moves a passive hero bot (a *Player) as it moves a training bot: the same
// lift, the same pull, and at least 85% of the planar travel (the slide after landing is the hero's own ground deceleration; since s113 the hero's
// TrackMovement sees the landing one step later, as the client does, so Piledriver's slide grew 0.25 -> 0.31 m: slack 0.35).
// The lift slack is 0.2 m: a player's Attach holds from the frame after its begin (holdAttached, the mover's modifier list), a
// training bot's at once, so Charge's pinned hero bot takes one step of the impact's push (10 m/s up: 0.16 m) before the pin.
func TestHeroBotKnocksMoveAsTrainingBots(t *testing.T) {
	t.Parallel()
	for _, c := range knockCases {
		t.Run(c.ability, func(t *testing.T) {
			t.Parallel()
			tr, hb := runKnockCase(t, c), runHeroBotKnockCase(t, c)
			t.Logf("%s/%s training away %.2f toward %.2f up %.2f planar %.2f | hero bot away %.2f toward %.2f up %.2f planar %.2f",
				c.hero, c.ability, tr.away, tr.toward, tr.up, tr.planar, hb.away, hb.toward, hb.up, hb.planar)
			if math.Abs(hb.up-tr.up) > 0.2 || hb.planar < 0.85*tr.planar-0.1 || hb.planar > tr.planar+0.35 {
				t.Errorf("%s moved the hero bot up %.2f planar %.2f m; a training bot up %.2f planar %.2f m", c.ability, hb.up, hb.planar, tr.up, tr.planar)
			}
		})
	}
}
