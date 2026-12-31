// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/expr"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Catches: "damage dealt" telling a hit scale (0x724) of 1 whatever the modifiers, so graph 0x1C7 never played its amplified
// body hit (n118 case > 1: n119, 0x2893). Zenyatta's Orb of Discord on an enemy (0x178 n12: damage taken x1.25), then his
// orbs at it: every hit must take the amplified sound; without the orb, the usual one (n120, 0x206).
func TestADiscordedEnemysHitsPlayTheAmplifiedHitSound(t *testing.T) {
	t.Parallel()
	for _, discord := range []bool{false, true} {
		name := "plain"
		if discord {
			name = "discord"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
				sceneHero{"Zen", heroNamed(t, "Zenyatta"), 0}, sceneHero{"Target", tankHero, 1})
			a, o := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(o, a, [3]float64{0, 0, 8})
			s.drive(0.5, actor{a, steady(input{held: true})}, actor{o, steady(input{})})
			at := o.mover.Position
			at[1] += 1.2
			yaw, pitch, _ := toward(a, at)
			if discord {
				s.drive(0.05, actor{a, steady(input{buttons: btnAbility2, yaw: yaw, pitch: pitch})}, actor{o, steady(input{})})
				s.drive(0.5, actor{a, steady(input{yaw: yaw, pitch: pitch, held: true})}, actor{o, steady(input{})})
			}
			played := map[int]int{}
			next := a.bodyScript.Comp.Ran
			a.bodyScript.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
				if next != nil {
					next(inst, node)
				}
				if inst.Graph.Index == 0x1C7 && (node.Pos == 119 || node.Pos == 120) {
					played[node.Pos]++
				}
			}
			s.drive(0.05, actor{a, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch})}, actor{o, steady(input{})})
			s.drive(0.8, actor{a, steady(input{yaw: yaw, pitch: pitch, held: true})}, actor{o, steady(input{})})
			want, other := 120, 119
			if discord {
				want, other = 119, 120
			}
			if played[want] == 0 || played[other] != 0 {
				t.Fatalf("hit sounds played %v, want n%d alone", played, want)
			}
		})
	}
}

// Catches: a hit on a target an invincible state holds telling the shooter nothing, so graph 0x1C7 never played its no-damage
// hit sound (n155 -> n157 -> n156 -> n118 case 0: n0, 0x2894) on a training bot whose invincibility sets the marker #28981
// (DD0 n34, 2535 n45). A Soldier: 76's rifle at a held enemy: with the marker the no-damage sound, without it none, and no
// "damage dealt" either way.
func TestAHitOnAnInvincibleTargetPlaysTheNoDamageSoundWhereItIsMarked(t *testing.T) {
	t.Parallel()
	for _, marked := range []bool{false, true} {
		t.Run(fmt.Sprint(marked), func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
				sceneHero{"Soldier", heroNamed(t, "Soldier: 76"), 0}, sceneHero{"Target", tankHero, 1})
			a, o := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(o, a, [3]float64{0, 0, 8})
			s.drive(0.5, actor{a, steady(input{held: true})}, actor{o, steady(input{})})
			s.a.m.combat.SetInvincible(o.Body(), nil, true)
			if marked {
				o.bodyScript.Comp.Set(28981, expr.F32(1))
			}
			played := map[int]int{}
			next := a.bodyScript.Comp.Ran
			a.bodyScript.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
				if next != nil {
					next(inst, node)
				}
				if inst.Graph.Index == 0x1C7 && (node.Pos == 0 || node.Pos == 1 || node.Pos == 120 || node.Pos == 155) {
					played[node.Pos]++
				}
			}
			at := o.mover.Position
			at[1] += 1.2
			yaw, pitch, _ := toward(a, at)
			before := healthOf(s, o)
			s.drive(0.5, actor{a, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})}, actor{o, steady(input{})})
			if lost := before - healthOf(s, o); lost != 0 || played[1] != 0 || played[120] != 0 {
				t.Fatalf("the held target lost %.1f, the shooter was told damage dealt %d times (n120 %d)", lost, played[1], played[120])
			}
			if played[155] == 0 {
				t.Fatalf("no hit on the invincible target was told (%v)", played)
			}
			if marked != (played[0] > 0) {
				t.Fatalf("marked %v: the no-damage sound n0 played %d times (%v)", marked, played[0], played)
			}
		})
	}
}
