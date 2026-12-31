// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// healthWorld is a HealthModifier world (the map objects', the mode scripts'): it keeps whom it was asked to hurt or heal.
type healthWorld struct {
	runtime.BaseWorld
	hit []uint32
}

func (w *healthWorld) ModifyHealth(target, _ uint32, _ float64, _ bool) {
	w.hit = append(w.hit, target)
}

// ls1: ModifyHealth gives its package to every entity of its target list in a HealthModifier world too, as the package
// path does (modifyHealthState.targets, the whole list). Catches: the target read by value (slot 4, the first entry).
func TestLs1ModifyHealthInAHealthWorldHurtsEveryTargetOfAList(t *testing.T) {
	t.Parallel()
	w := &healthWorld{}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateModifyHealth", `, "m_finishStateAfterModification": 1, "m_healthPoolOwner": `+dynamicVar(20)+
			`, "m_modifyHealth": {"$": "STUStatescriptModifyHealth", "m_amount": `+floatVar(10)+`}`))
	writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}, expr.Entity{ID: attacker}})
	inst.State(0).Begin(0)
	if len(w.hit) != 2 || w.hit[0] != bystander || w.hit[1] != attacker {
		t.Fatalf("hit %08X, want %08X and %08X", w.hit, bystander, attacker)
	}
}

// ls1: a one-shot ModifyHealth (m_finishStateAfterModification) in a state's subgraph whose finished plug links on finishes once it has given
// its package, so its graph's own per-target loop goes on: Meteor Strike 0xC51 n7 (n48's subgraph) -> n8 -> n3 #39 + 1.
// Catches: such a state left on (the strike hurt one of three enemies, match TestLs1MeteorStrikeHitsEveryTarget).
func TestLs1OneShotModifyHealthInASubgraphFinishesWhenItsFinishedPlugLinks(t *testing.T) {
	t.Parallel()
	w := &packageWorld{}
	c, inst := rigOn(t, w, []int{0, 1, 2},
		node(0, 0, "STUStatescriptState", `, "m_subgraphPlug": `+subgraphPlug(1)),
		node(1, 1, "STUStatescriptStateModifyHealth", `, "m_finishStateAfterModification": 1, "m_healthPoolOwner": `+dynamicVar(20)+
			`, "m_modifyHealth": {"$": "STUStatescriptModifyHealth"}, "m_onFinishedPlug": `+plug(2)),
		node(2, 2, "STUStatescriptStateWait", `, "m_timeout": `+floatVar(5)))
	writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}})
	inst.State(0).Begin(0)
	for f := 1; f <= 3; f++ {
		c.RunFrame(f, nil)
	}
	if len(w.shares) != 1 {
		t.Fatalf("packages %v, want one", w.shares)
	}
	if inst.State(1).Active || !inst.State(2).Active {
		t.Fatalf("one-shot on=%v, its finished plug's state on=%v; want off, on", inst.State(1).Active, inst.State(2).Active)
	}
}

// A one-shot ModifyHealth in a state's subgraph that a sibling's plug begins, not the parent's subgraph plug, finishes once
// it has given its package: Call Mech's landing 0x26A n36, begun by the TrackTargets n35's begin plug inside the Anim n48's
// subgraph. Catches: such a state left on as its parent's, which hurt each enemy that came into the track for the whole
// 1 s Wait n49, not only those under the landing.
func TestAOneShotModifyHealthASiblingBeginsInASubgraphHitsOnlyTheTargetsOfItsBegin(t *testing.T) {
	t.Parallel()
	w := &packageWorld{}
	sub := `{"$": "STUStatescriptOutputPlug", "links": [[2, "m_beginPlug"]], "m_subgraphStateIndices": [1, 2]}`
	c, inst := rigOn(t, w, []int{0, 1, 2},
		node(0, 0, "STUStatescriptState", `, "m_subgraphPlug": `+sub),
		node(1, 1, "STUStatescriptStateModifyHealth", `, "m_finishStateAfterModification": 1, "m_healthPoolOwner": `+dynamicVar(20)+
			`, "m_modifyHealth": {"$": "STUStatescriptModifyHealth"}`),
		node(2, 2, "STUStatescriptState", `, "m_onBeginPlug": `+plug(1)))
	writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}})
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}, expr.Entity{ID: victim}})
	for f := 2; f <= 4; f++ {
		c.RunFrame(f, nil)
	}
	if len(w.shares) != 1 {
		t.Fatalf("packages %v, want one: the target that joined after the begin was hit too", w.shares)
	}
	if inst.State(1).Active {
		t.Fatal("the one-shot is still on")
	}
}

// A one-shot ModifyHealth that a BooleanSwitch on a one-slot target list begins on true, as Shield Bash 0xEE3 lays it out
// (TrackTargets n17, m_maxNumberOfTargets 1, writes #375; BooleanSwitch n16 on #375 begins n15 on true): each target the
// list takes after it was empty is hit once, and a target held in the list is not hit again. In the bash itself a second
// target never comes: the hit also sets #488 (n16 -> n140) and transition n143 ends MovementMod n20, which holds n17
// (match TestShieldBashEndsOnItsHitFrame). Catches: the one-shot not begun again for a later target, or a held one hit twice.
func TestAOneShotModifyHealthASwitchBeginsHitsEachTargetOfAOneSlotList(t *testing.T) {
	t.Parallel()
	w := &packageWorld{}
	sub := `{"$": "STUStatescriptOutputPlug", "links": [[2, "m_beginPlug"]], "m_subgraphStateIndices": [1, 2]}`
	c, inst := rigOn(t, w, []int{0, 1, 2},
		node(0, 0, "STUStatescriptState", `, "m_subgraphPlug": `+sub),
		node(1, 1, "STUStatescriptStateModifyHealth", `, "m_finishStateAfterModification": 1, "m_healthPoolOwner": `+dynamicVar(20)+
			`, "m_modifyHealth": {"$": "STUStatescriptModifyHealth"}`),
		node(2, 2, "STUStatescriptStateBooleanSwitch", `, "m_condition": `+dynamicVar(20)+`, "m_onTruePlug": `+plug(1)))
	writeVar(inst, 20, expr.Array{})
	inst.State(0).Begin(0)
	frame := 1
	run := func(list expr.Array) {
		writeVar(inst, 20, list)
		for end := frame + 3; frame < end; frame++ {
			c.RunFrame(frame, nil)
		}
	}
	run(expr.Array{expr.Entity{ID: bystander}})
	if len(w.shares) != 1 || inst.State(1).Active {
		t.Fatalf("after the first enemy: packages %v, one-shot on=%v; want one, off", w.shares, inst.State(1).Active)
	}
	run(expr.Array{})
	run(expr.Array{expr.Entity{ID: victim}})
	if len(w.shares) != 2 {
		t.Fatalf("packages %v, want two: one for each enemy", w.shares)
	}
}
