// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// assassinBody is the Assassin's body (guidname.HeroAssassin's m_gameplayEntity), which makes her made controller 0x1EBE.
const assassinBody = 0x0400000000001EBD

// Catches: a made controller's world answering no movement, so the made Assassin's controller 0x1158 never had its
// TrackMovement n19 (m_entity GetPrimaryPossessedEntity of GetOwner) write #545, whose rise (n71 -> #14659) opens her attack
// (n18); and the filter of n57 refusing her victim on the condition #14653 that n69 writes only after n9's true subgraph ran
// it. Then the knock: a teammate's quick melee pushes her, the push
// tells her body 0x83A (87bbc9d85), 0x1460 relays it to her controller, whose 0x1158 (rid 75) takes #59 from 2 to 3 and she
// lets go of button 36, which ends the pin (0x1157 n23, state 18).
func TestAMadeAssassinPinsAndAKnockOnHerFreesTheVictim(t *testing.T) {
	a, victim := retributionBench(t, guidname.CardRetributionStoryNormal)
	helper := a.join(2, "Helper", 0)
	a.spawn(helper)
	a.runToPlay()
	f := victim.feet()
	helper.mover.Relocate([3]float64{f[0] + 20, f[1], f[2]})
	id, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: assassinBody, Maker: GameModeEntity, HasTeam: true,
		Team: 1, Position: expr.Vec3{X: f[0] + 2, Y: f[1], Z: f[2]}})
	if !ok {
		t.Fatal("the Assassin's body was not made")
	}
	assassin := a.m.made.Get(id)
	control := a.unitControl(assassin)
	if control == nil {
		t.Fatal("the Assassin's body has no made controller")
	}
	pinning := func() bool {
		in := assassin.Script().Comp.Running(0x1157)
		return in != nil && in.State(18) != nil && in.State(18).Active
	}
	attack := func() int {
		if in := control.Component().Running(0x1158); in != nil {
			if v := in.FindVar(expr.InstanceScope, 59, false); v != nil {
				return expr.ToInt(v.Value(), 0)
			}
		}
		return 0
	}
	for end := a.now + 20; a.now < end && !pinning(); {
		a.combatHeal(victim)
		a.live(0.016, victim, helper)
	}
	if !pinning() || attack() != 2 {
		t.Fatalf("the made Assassin 2 m from the player: pinning %v, her controller's attack state #59 %d; want the pin, state 2", pinning(), attack())
	}
	for range 60 { // the pin holds while nothing frees him: it has no timer
		a.combatHeal(victim)
		a.live(0.016, victim, helper)
	}
	if !pinning() {
		t.Fatal("the pin ended with nothing to end it")
	}
	at := assassin.Position
	helper.mover.Relocate([3]float64{at.X, at.Y, at.Z - 1.5})
	freed := -1
	for i := 0; i < 50 && freed < 0; i++ {
		yaw, pitch := symAimAt(a, helper, [3]float64{assassin.Position.X, assassin.Position.Y + 1.2, assassin.Position.Z})
		buttons := 0
		if i == 0 {
			buttons = hk4Melee
		}
		helper.TakeCommands([]commands.Command{{Frame: commandsOf(helper) + 1, Subframe: commands.NoSubframe, Yaw: yaw, Pitch: pitch, Buttons: buttons}})
		a.combatHeal(victim)
		a.step()
		if !pinning() {
			freed = i
		}
	}
	if freed < 0 || attack() != 3 {
		t.Fatalf("after a teammate's quick melee on her: freed at tick %d (-1: never), her controller's attack state #59 %d; want freed, state 3", freed, attack())
	}
}
