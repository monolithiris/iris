// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: the assemble cut (admin phase-time ... assemble, autotest's 1 s cut) shortening a timer that is not the assemble
// stage's. Skirmish's 0x0D76 holds the playing message 0x694 from its root state (n2) and counts the whole match on 0x517 (1800 s,
// n105), so a plain cut there ended the match at once; with PhaseOptions.Assemble it is refused and the timer stays. Control's
// graph raises the assemble message 0x692 in its assemble stage: the cut is taken there and refused once the assembly is over.
func TestThePhaseTimeAssembleCutTouchesOnlyTheAssembleStage(t *testing.T) {
	t.Parallel()
	assemble := gamehost.PhaseOptions{Assemble: true}
	t.Run("Skirmish", func(t *testing.T) {
		t.Parallel()
		game := practice([2]int{1, 1})
		game.MapGUID, game.ModeGUID = guidname.MapKingsRow, guidname.ModeSkirmish
		game.Placeables = enteredOf(t, game.MapGUID, game.ModeGUID)
		a := newBenchWith(t, game, nil)
		p := a.join(1, "A", 0)
		a.spawn(p)
		for i := 0; i < 180; i++ {
			a.step()
		}
		if !a.m.modeFromGraph() {
			t.Skip("Skirmish's graph does not run")
		}
		r := a.m.modePlay.mode
		before, ok := r.Seconds()
		if !ok {
			t.Fatal("Skirmish's graph has no timer (0x517)")
		}
		if _, err := a.m.SetRemainingTime(p, 1, assemble); !errors.Is(err, gamehost.ErrNotAssembling) {
			t.Fatalf("assemble cut on Skirmish: err %v, want ErrNotAssembling", err)
		}
		if now, _ := r.Seconds(); now != before || a.m.over() {
			t.Fatalf("after the refused cut: timer %v (was %v), over %v", now, before, a.m.over())
		}
	})
	t.Run("Control", func(t *testing.T) {
		t.Parallel()
		game := practice([2]int{1, 1})
		game.MapGUID, game.ModeGUID = guidname.MapLijiangTower, guidname.ModeControl
		game.Placeables = enteredOf(t, game.MapGUID, game.ModeGUID)
		a := newBenchWith(t, game, nil)
		p := a.join(1, "A", 0)
		a.spawn(p)
		a.pick(p, chargeHero)
		raised := func() bool { return a.m.modePlay.mode != nil && a.m.modePlay.mode.Raised(guidname.MessageAssembling) }
		for i := 0; i < 120*62 && !(a.m.assembling() && raised()); i++ {
			a.step()
		}
		if !a.m.modeFromGraph() || !raised() || !a.m.assembling() {
			t.Fatalf("Control: graph %v, assemble message %v, assembling %v", a.m.modeFromGraph(), raised(), a.m.assembling())
		}
		if _, err := a.m.SetRemainingTime(p, 1, assemble); err != nil {
			t.Fatalf("assemble cut while assembling: %v", err)
		}
		for i := 0; i < 10*62 && a.m.assembling(); i++ {
			a.step()
		}
		if a.m.assembling() || a.m.over() {
			t.Fatalf("10 s after the 1 s cut: assembling %v, over %v", a.m.assembling(), a.m.over())
		}
		if _, err := a.m.SetRemainingTime(p, 1, assemble); !errors.Is(err, gamehost.ErrNotAssembling) {
			t.Fatalf("assemble cut after the assembly: err %v, want ErrNotAssembling", err)
		}
	})
}

// Catches: the matrix's target bot shooting back (its damage muddied the weapon rows' check): a passive bot (BotOptions.Passive,
// admin bot ... passive) gets no AI controller, so it neither turns, walks nor presses a button; a plain bot of the same hero gets one.
func TestAPassiveBotHasNoBrainAndStands(t *testing.T) {
	t.Parallel()
	s, p := botScene(t, chargeHero)
	passive := spawnBotOf(t, s, p, guidname.HeroRoadhog, gamehost.BotOptions{Passive: true})
	at, yaw := passive.mover.Position, passive.bot.yaw
	s.drive(2, actor{p, steady(input{})})
	if passive.bot.brain != nil {
		t.Fatal("the passive bot got an AI controller")
	}
	if d := math.Hypot(passive.mover.Position[0]-at[0], passive.mover.Position[2]-at[2]); d > 0.05 || passive.bot.yaw != yaw {
		t.Fatalf("the passive bot moved %.2f m, yaw %d -> %d", d, yaw, passive.bot.yaw)
	}
	// the plain bot comes after the check: since sh6 it thinks and fights (heroBot.fights), and its body put on the same
	// spot pushes its passive teammate (a teammate's body is a soft obstacle)
	plain := spawnBotOf(t, s, p, guidname.HeroRoadhog)
	s.drive(0.5, actor{p, steady(input{})})
	if plain.bot.brain == nil {
		t.Fatal("the plain bot got no AI controller (Roadhog's body names the hero AI 0x1853)")
	}
}

// Catches: a batch row's bots staying behind (the next row's admin bot was refused: the match had as many bots as it takes):
// RemoveBots (admin bots-off) takes every bot the player put in, passive or not, out of the match's list.
func TestRemoveBotsTakesAPlayersBotsOut(t *testing.T) {
	t.Parallel()
	s, p := botScene(t, chargeHero)
	spawnBotOf(t, s, p, guidname.HeroRoadhog, gamehost.BotOptions{Passive: true})
	spawnBotOf(t, s, p, guidname.HeroTracer)
	s.drive(0.5, actor{p, steady(input{})})
	if n := s.a.m.RemoveBots(p); n != 2 {
		t.Fatalf("RemoveBots took %d bots, want 2", n)
	}
	s.drive(0.5, actor{p, steady(input{})})
	if live := s.a.m.testBots(); live != 0 {
		t.Fatalf("%d test bots left after RemoveBots", live)
	}
}
