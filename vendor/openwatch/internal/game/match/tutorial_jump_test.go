// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/expr"
)

// The test command mode-state (Match.JumpModeState, runtime.Instance.JumpTo; autotest tutoriallesson visor) jumps into 0xB58's Visor lesson: n184 (its gate, #6812 && #6379>=3 && !#6704) begins with
// the lessons before it ended and their actions run, so its false subgraph n192 (the Visor phase) stands and the body's Visor is
// let go as the step lets it go (0x575 from n23, run for the skipped voice line n73; 0x576 n11 and 0x57B n17 inside n192).
func TestTheLessonJumpReachesTheAbilityStepsVisorPhase(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 3)
	a.m.mode.Comp.Set(tutorialPhaseVar, 4)
	a.play(p, 0, 3)
	j, err := a.m.JumpModeState(p, 0xB58, 184)
	if err != nil || len(j.Ended) == 0 {
		t.Fatalf("mode-state: %+v, %v", j, err)
	}
	if _, err := a.m.JumpModeState(p, 0xB58, 1); err == nil {
		t.Errorf("a jump to an action (n1) was taken")
	}
	a.play(p, 0, 3)
	value := func(id int) expr.Value {
		if v := p.bodyScript.Comp.EntityVar(id, false); v != nil {
			return v.Value()
		}
		return nil
	}
	on := map[int]bool{}
	for _, s := range a.stepInstance(0xB58).States() {
		if s.Active && s.Node != nil {
			on[s.Node.Pos] = true
		}
	}
	if !on[192] {
		t.Errorf("the Visor phase n192 is not up")
	}
	if value(0x18E7) == true || expr.Float(value(0x156)) <= 0 {
		t.Errorf("the Visor: lock %v, charge %v", value(0x18E7), value(0x156))
	}
}

// The test command mode-pass (Match.PassModeVar, runtime.Instance.PassTo; autotest tutorialstep) passes the Tutorial's steps one
// by one: each step graph is played on to its write of the next TutorialCurrentPhase (0xB55 n36 = 2 after n97, 0xB56 n67 = 3
// after n2, 0xB57 n57 = 4 after n88), its lessons' actions run on the way, side branches with them (0xB57 n4's onBegin wait n43,
// then 0x57A, 0x59C and n60's 0x579). So the body's 0xB40 has let go of every lock the three steps let go, as after played
// steps, and the steps' bots are not made (the player would have destroyed them).
func TestTheModePassCommandPassesTheTutorialsStepsWithWhatTheyHandOn(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 3)
	var ran []string
	for step := 1; step < 4; step++ {
		got, err := a.m.PassModeVar(p, tutorialPhaseVar)
		if err != nil || got.Var == nil || expr.Int(got.Var.Now) != step+1 {
			t.Fatalf("pass from step %d: %+v, %v", step, got, err)
		}
		ran = append(ran, fmt.Sprintf("%#x %v", got.Graph, got.Ran))
		a.play(p, 0, 3)
	}
	if a.phase() != 4 || len(a.stepStates(0xB58)) < 2 {
		t.Fatalf("after the passes (%v): step %d, 0xB58 %v", ran, a.phase(), a.stepStates(0xB58))
	}
	for _, b := range a.m.bots {
		t.Errorf("a pass made a bot: %s %08X (passes %v)", b.Name, b.Entity, ran)
	}
	// 0xB40's locks the first three steps let go (their messages end the stacks at m_abortPlug): n13 PrimaryAction (0x50F),
	// n39 TutorialDisableWeapon (0x579), n62 DisableQuickMelee (0x59C), n88 HideWeaponModel (0x605), n93 ReticleEnabled 0
	// (0x606), n102 (0x433)
	locks := map[int]string{13: "PrimaryAction", 39: "TutorialDisableWeapon", 62: "DisableQuickMelee", 88: "HideWeaponModel", 93: "ReticleEnabled 0", 102: "0x4F9"}
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index != 0xB40 {
			continue
		}
		for _, s := range inst.States() {
			if s.Active && s.Node != nil && locks[s.Node.Pos] != "" {
				t.Errorf("the body's lock 0xB40 n%d (%s) stands after the passes %v", s.Node.Pos, locks[s.Node.Pos], ran)
			}
		}
	}
	if _, err := a.m.JumpModeState(p, 0xB58, 184); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 3)
	if v := p.bodyScript.Comp.EntityVar(0x18E7, false); v != nil && v.Value() == true {
		t.Errorf("the Visor is still locked after the Visor jump")
	}
	if len(a.m.bots) != 3 {
		t.Errorf("the Visor lesson has %d bots, want its 3", len(a.m.bots))
	}
	t.Logf("passes %v", ran)
}
