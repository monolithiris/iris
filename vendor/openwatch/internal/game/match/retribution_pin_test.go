// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// The Assassin's pin (0x1157 n23, state 18) has no timer; it ends when her AI lets go of button 36 (0x1158: #59 = 3 on 40% of
// her most health lost, on 0xAA3, on 0x83A). A quick melee is named nowhere in her graphs: it frees through its push (the hero's
// quick melee carries m_knockbackRings), which on the original server raises 0x83A (receivers 0x1460 n31, 0x006E, 0x023A n74,
// 0x0075, 0x13AA; no sender in the data and the id in neither client image). The engine tells her made body 0x83A with the push
// (combat.knockedMessage). The victim cannot free himself: 0x1177 on him holds his shared #33 at priority 0x15 and his weapon's presenter gate #3772 false.

// pinBench is a Retribution play with the viewer and a teammate 20 m off (the free hero the line-up gives him), and an Assassin
// 2 m from the viewer holding him in her pin; it returns the pinned player first.
func pinBench(t *testing.T) (a *bench, victim, helper *Player, assassin *entities.Entity, pinning, blinked func() bool) {
	t.Helper()
	a, victim = retributionBench(t, guidname.CardRetributionStoryNormal)
	helper = a.join(2, "Helper", 0)
	a.spawn(helper)
	a.runToPlay()
	f := victim.feet()
	helper.mover.Relocate([3]float64{f[0] + 20, f[1], f[2]})
	// her body made on its controller as TestAMadeAssassinPinsAndAKnockOnHerFreesTheVictim makes it: no ecology scripts, so no blink
	// in first (a roster unit's 0x13C3 blinks her toward the target her controller chooses, the helper as often as not)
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
		return in != nil && in.State(6) != nil && in.State(6).Active // n24, her blink's wait after 0x9DA (0x1157 n29)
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

// meleeOnce has the player press quick melee once aimed at the Assassin's chest and runs the match for the given seconds; it
// gives the health she lost, how many ticks after her first loss her pin (n23) was off (-1: still on) and whether 0x9DA
// reached her blink.
func meleeOnce(a *bench, by, victim *Player, assassin *entities.Entity, seconds float64, pinning, blinked func() bool) (lost float64, after int, took bool) {
	before := a.m.combat.VitalsAt(assassin.ID).Total()
	lowest, hit, after := before, -1, -1
	for i, end := 0, a.now+seconds; a.now < end; i++ {
		aim := a.unitFeet(assassin)
		aim[1] += 0.7 * eyeHeightOf(assassin.Mover())
		yaw, pitch := symAimAt(a, by, aim)
		buttons := 0
		if i == 0 {
			buttons = hk4Melee
		}
		by.TakeCommands([]commands.Command{{Frame: commandsOf(by) + 1, Subframe: commands.NoSubframe, Yaw: yaw, Pitch: pitch, Buttons: buttons}})
		a.combatHeal(victim)
		a.step()
		lowest = min(lowest, a.m.combat.VitalsAt(assassin.ID).Total())
		if hit < 0 && lowest < before {
			hit = i
		}
		if hit >= 0 && after < 0 && !pinning() {
			after = i - hit
		}
		took = took || blinked()
	}
	return before - lowest, after, took
}

// Catches: the push rule untested since the join (its test went with the earlier branch's side). A teammate's quick melee
// hurts her (one ordinary hit), pushes her, and the pin ends at once; she sends 0x9DA (0x1157 n29) and her blink takes it.
func TestARetributionTeammatesQuickMeleeFreesThePinnedPlayer(t *testing.T) {
	a, victim, helper, assassin, pinning, blinked := pinBench(t)
	at := a.unitFeet(assassin)
	helper.mover.Relocate([3]float64{at[0], at[1], at[2] - 1.5})
	lost, after, took := meleeOnce(a, helper, victim, assassin, 0.8, pinning, blinked)
	if lost <= 0 || lost > 50 {
		t.Fatalf("one quick melee did %.1f damage; want one ordinary hit", lost)
	}
	if after < 0 || after > 2 || !took {
		t.Fatalf("after a teammate's quick melee: the pin ended %d ticks after the hit (-1: never), her blink took 0x9DA %v", after, took)
	}
}

// The pinned player's own quick melee leaves her pinning: 0x1177 on him holds his action stack and his weapon.
func TestARetributionPinnedPlayersOwnQuickMeleeDoesNotFreeHim(t *testing.T) {
	a, victim, _, assassin, pinning, blinked := pinBench(t)
	lost, _, _ := meleeOnce(a, victim, victim, assassin, 0.8, pinning, blinked)
	if !pinning() || blinked() {
		t.Fatalf("after the victim's own quick melee (%.1f damage to her): pinning %v, her blink took 0x9DA %v; want held", lost, pinning(), blinked())
	}
}
