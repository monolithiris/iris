// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// btnFirstAbility is the first ability's button (Shift).
const btnFirstAbility = 0x08

// interruptBench is pinBench with the helper playing the hero named: Retribution's viewer pinned by a made Assassin 2 m off,
// the helper 20 m off. It returns the pinned player first.
func interruptBench(t *testing.T, card, helperHero uint64) (a *bench, victim, helper *Player, assassin *entities.Entity, pinning, blinked func() bool) {
	t.Helper()
	a, victim = retributionBench(t, card)
	helper = a.join(2, "Helper", 0)
	a.spawn(helper)
	for waited := 0.0; !helper.picked.IsSet(); waited += 0.5 {
		if waited > 150 {
			t.Fatal("the helper's pick was never taken")
		}
		if a.m.mode.Comp.Running(archives.MovieGraph) == nil {
			a.pick(helper, helperHero)
		}
		a.run(0.5)
	}
	a.runToPlay()
	if helper.hero.GUID != helperHero {
		t.Fatalf("the helper plays %X, not %X", helper.hero.GUID, helperHero)
	}
	f := victim.feet()
	helper.mover.Relocate([3]float64{f[0] + 20, f[1], f[2]})
	id, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: assassinBody, Maker: GameModeEntity, HasTeam: true,
		Team: 1, Position: expr.Vec3{X: f[0] + 2, Y: f[1], Z: f[2]}})
	if !ok {
		t.Fatal("the Assassin's body was not made")
	}
	assassin = a.m.made.Get(id)
	pinning = func() bool {
		in := assassin.Script().Comp.Running(0x1157)
		return in != nil && in.State(18) != nil && in.State(18).Active // n23
	}
	blinked = func() bool {
		in := assassin.Script().Comp.Running(0x13C3)
		return in != nil && in.State(6) != nil && in.State(6).Active // n24
	}
	for end := a.now + 20; a.now < end && !pinning(); {
		a.combatHeal(victim)
		a.live(0.016, victim, helper)
	}
	if !pinning() {
		t.Fatal("she never pinned the player 2 m off")
	}
	if held := assassin.Script().Comp.Running(0x1157).FindVar(expr.InstanceScope, 536, false); held != nil && expr.ToEntity(held.Value()) == helper.body {
		victim, helper = helper, victim
	}
	return a, victim, helper, assassin, pinning, blinked
}

// pressAt has the player press the buttons (held when hold) aimed at the pinned player's chest, where she holds him, from 3 m in front of
// him, then aim on for the given seconds or until done; the victim is kept whole (assisted: the test heals the pinned player).
func pressAt(a *bench, by, victim *Player, buttons int, hold bool, seconds float64, done func() bool) {
	at := victim.feet()
	by.mover.Relocate([3]float64{at[0], at[1], at[2] - 3})
	for i, end := 0, a.now+seconds; a.now < end && !done(); i++ {
		aim := victim.feet()
		aim[1] += 1.2
		yaw, pitch := symAimAt(a, by, aim)
		press := 0
		if i == 0 || hold {
			press = buttons
		}
		by.TakeCommands([]commands.Command{{Frame: commandsOf(by) + 1, Subframe: commands.NoSubframe, Yaw: yaw, Pitch: pitch, Buttons: press}})
		a.combatHeal(victim)
		a.step()
	}
}

// interruptCase has a hero use an ability (held for the seconds when hold) on a made Assassin pinning his teammate. It fails
// the test unless her pin (0x1157 n23) ends within the seconds while the status graph runs on her body and she does not blink:
// the pin ends by a higher stack on her #33 (above the pin's own, 0x1157 n12 at 0x0C4...02, level -10), not by her AI letting
// go of button 36 (0x1158 #59 = 3), which sends 0x9DA (0x1157 n29) to her blink. Graph 0 asserts nothing ran: the pin must
// hold. Assisted: the pinned player is healed and the hero placed 3 m in front of him.
func interruptCase(t *testing.T, card, hero uint64, buttons int, hold bool, seconds float64, status int) {
	t.Helper()
	a, victim, helper, assassin, pinning, blinked := interruptBench(t, card, hero)
	ran := false
	pressAt(a, helper, victim, buttons, hold, seconds, func() bool {
		ran = ran || status != 0 && assassin.Script().Comp.Running(status) != nil
		return !pinning()
	})
	switch {
	case status == 0 && !pinning():
		t.Fatalf("her pin ended in %.1f s with nothing done to her", seconds)
	case status != 0 && (pinning() || !ran):
		t.Fatalf("within %.1f s: pinning %v, %04X ran on her body %v", seconds, pinning(), status, ran)
	case blinked():
		t.Fatal("the pin ended by her letting go (her blink took 0x9DA), not by the status's #33")
	}
}

// The bench's pin holds with nothing done to her, so the interrupts below are the abilities'.
func TestAMadeAssassinsPinHoldsWithNothingDone(t *testing.T) {
	interruptCase(t, guidname.CardRetributionAllHeroesNormal, guidname.HeroMei, 0, false, 3, 0)
}

// A stun: Cassidy's Flashbang (0x01E9 n7) explodes with the aura 0x04A...79, whose graph 0x0228 plays the stun 0x224E on its
// owner on message 0x0F (n1 -> n7); 0x224E n33 stacks her #33 at 0x0C4...15 (level 20).
func TestAMadeAssassinsPinEndsUnderCassidysFlashbang(t *testing.T) {
	interruptCase(t, guidname.CardRetributionStoryNormal, guidname.HeroCassidy, btnAbility2, false, 0.5, 0x224E)
}

// Sleep: Ana's Sleep Dart puts its aura (graph 0x0BDE) on her, and the stun 0x224E runs.
func TestAMadeAssassinsPinEndsUnderAnasSleepDart(t *testing.T) {
	interruptCase(t, guidname.CardRetributionAllHeroesNormal, guidname.HeroAna, btnFirstAbility, false, 1.5, 0x224E)
}

// A hook: Roadhog's Chain Hook runs 0x01C9 on her, whose n1 stacks her #33 at 0x0C4...15.
func TestAMadeAssassinsPinEndsUnderRoadhogsHook(t *testing.T) {
	interruptCase(t, guidname.CardRetributionAllHeroesNormal, guidname.HeroRoadhog, btnFirstAbility, false, 1.5, 0x01C9)
}

// A freeze: Mei's stream held on her runs 0x0B77 and 0x05E7 on her body, then the stun 0x224E.
func TestAMadeAssassinsPinEndsUnderMeisFreeze(t *testing.T) {
	interruptCase(t, guidname.CardRetributionAllHeroesNormal, guidname.HeroMei, btnPrimary, true, 3, 0x224E)
}
