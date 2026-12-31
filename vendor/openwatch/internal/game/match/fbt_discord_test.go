// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// discordVar is a variable of Zenyatta's Orb of Discord graph (0x176) instance: #1606 is the orb's target.
func discordVar(p *Player, id int) expr.Value {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph != nil && inst.Graph.Index == 0x176 {
			if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
				return v.Value()
			}
		}
	}
	return nil
}

// Live 1103 (Boi): Orb of Discord cast at an enemy exactly as he died left its target shown as "UNSPECIFIED" (a null text: the
// client's UX names an entity it no longer has). 0x176: E (n23) -> TrackTargets n41 -> n21/n18/n14/n12 -> n51 -> n11
// #1606 = #375[0]; the server-only n16 ((health of #1606 <= 0) || ...) -> n15 #1606 = 0 takes the orb off a dead target.
// Zenyatta casts at an enemy 8 m ahead whom nothing hurt yet, and the enemy is killed (the tick before, the same tick, the
// ticks after, half a second later); the orb's target must not stay on the dead (later gone) body. It did whenever the enemy
// died after the cast: the server had no health record for a body nothing had hurt, so n16's health read had no answer when
// #1606 was written, the switch was not polled, and it never saw the death (Combat.VitalsAt).
func TestOrbOfDiscordLeavesAnEnemyWhoDiesAsItIsCast(t *testing.T) {
	t.Parallel()
	var zen uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Zenyatta" {
			zen = h.GUID
		}
	}
	for _, killAt := range []int{-1, 0, 1, 2, 30} {
		s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", zen, 0}, sceneHero{"Bravo", tankHero, 1})
		a, foe := s.order[0], s.order[1]
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(foe, a, [3]float64{0, 0, 8})
		yaw, pitch, _ := toward(a, [3]float64{foe.mover.Position[0], foe.mover.Position[1] + 1, foe.mover.Position[2]})
		look := input{yaw: yaw, pitch: pitch, held: true}
		s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
		body := foe.Body()
		for i := -2; i < 34; i++ {
			in := look
			if i == 0 {
				in.buttons = btnAbility2
			}
			if i == killAt {
				s.a.m.combat.Kill(foe, a)
			}
			s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		}
		s.drive(1, actor{a, steady(look)}, actor{foe, steady(input{})})
		got := discordVar(a, 1606)
		t.Logf("kill at %d: 1 s later #1606 %v (dead body %d)", killAt, got, body)
		if e, ok := got.(expr.Entity); ok && e.ID != 0 {
			t.Errorf("kill at tick %d of the cast: the orb's target #1606 is still %v 1 s after the enemy (body %d) died", killAt, got, body)
		}
	}
}

// Live key 0020-901 (2026-11-14): 0.2 s after the cast (n32's Wait) n48 begins n90, (pool 0 of #1606 > 0), whose true branch
// flies the orb (n10 ChaseVar #1612 to the target, n19 #1608, n5 the orb). The client flew it; the server read the living
// target's health as 0 (the evaluator's null identifier m_healthPoolFamily taken as identifier 0, which no part names) and skipped
// the flight. CODE: the list slot +0x70 of the health component sums every part of the kind.
func TestOrbOfDiscordFliesToALivingTarget(t *testing.T) {
	t.Parallel()
	var zen uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Zenyatta" {
			zen = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", zen, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 8})
	yaw, pitch, _ := toward(a, [3]float64{foe.mover.Position[0], foe.mover.Position[1] + 1, foe.mover.Position[2]})
	look := input{yaw: yaw, pitch: pitch, held: true}
	s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
	flew := false
	for i := 0; i < 30 && !flew; i++ {
		in := look
		if i == 0 {
			in.buttons = btnAbility2
		}
		s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		for _, inst := range a.bodyScript.Comp.Instances() {
			if inst.Graph != nil && inst.Graph.Index == 0x176 {
				for _, st := range inst.States() {
					flew = flew || st.Active && st.Node != nil && st.Node.Pos == 10
				}
			}
		}
	}
	if !flew {
		t.Errorf("the orb never flew (0x176 n10 ChaseVar not begun) to a living target: #1606 %v", discordVar(a, 1606))
	}
}

// Live 20261115-003801: 0x176 n90 (state 43, pool 0 of #1606 > 0) stayed off on Zenyatta's client (i4n77 real row): it
// asks the target's health, and a pool native about an entity her client does not hold was untrusted. Her client has the
// target with its component 51 (combat.sendHealth) and its evaluator reads that component,
// so the switch is sent while on (runtime.poolNatives).
// Catches: a pool getter about an enemy the owner's client has counting as untrusted.
func TestOrbOfDiscordTargetHealthSwitchIsSent(t *testing.T) {
	t.Parallel()
	var zen uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Zenyatta" {
			zen = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", zen, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 8})
	yaw, pitch, _ := toward(a, [3]float64{foe.mover.Position[0], foe.mover.Position[1] + 1, foe.mover.Position[2]})
	look := input{yaw: yaw, pitch: pitch, held: true}
	s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
	a.seen.add(foe.body, true) // the scene runs no RemoteMovements, which marks a body the client has
	for i := 0; i < 30; i++ {
		in := look
		if i == 0 {
			in.buttons = btnAbility2
		}
		s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		snap := a.bodyScript.Snapshot()
		for _, inst := range a.bodyScript.Comp.Instances() {
			if inst.Graph == nil || inst.Graph.Index != 0x176 {
				continue
			}
			for _, st := range inst.States() {
				if !st.Active || st.Node == nil || st.Node.Pos != 90 {
					continue
				}
				if !st.Natives["STUConfigVarGetEntityHealth"+runtime.HeldSuffix] {
					t.Fatalf("n90 natives %v: want the target's health as a trusted read", st.Natives)
				}
				if info, ok := snap.States.Get(driver.StateKey{inst.ID, st.Index}); !ok || !info.Active {
					t.Fatalf("n90 (state %d, natives %v) is on on the server but not sent", st.Index, st.Natives)
				}
				return
			}
		}
	}
	t.Fatal("0x176 n90 never began")
}
