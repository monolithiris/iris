// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/combat"
)

// Catches: a Talon unit that stands and takes fire. The Trooper's body 0x1D40 puts 0xE20 (hits, flinch, ragdoll), 0xE5E and its
// hit reactions 0x1231 into 0xE62's PlayScript slots as graphs with a subscript configuration (#9706, #9707, #9711); the server
// launched none, so 0x1231 n6 (STUStatescriptStateAIHitReactions) was never on and no hit sent 0x77A. With them running, a hit
// of 50 (0x1231 n6's reaction 0x255F, range 40 to 70) takes 0xE20 n4's living branch to its flinch clip n11. ASSISTED: the hit
// is a blast the test sets off at the unit, not a player's shot.
func TestATroopersBodyRunsItsSlotGraphsAndFlinchesAtAHit(t *testing.T) {
	a, body, _, p := rosterUnit(t, 0x0D80000000002DBF, 5)
	comp := body.Script().Comp
	for _, g := range []int{0xE20, 0xE5E, 0x1231} {
		if comp.Running(g) == nil {
			t.Errorf("the Trooper's body does not run %#x", g)
		}
	}
	reactions := comp.StatesOf("STUStatescriptStateAIHitReactions")
	if len(reactions) != 1 || !reactions[0].Active || reactions[0].Inst.Graph.Index != 0x1231 {
		t.Fatalf("hit reactions states %v, want 0x1231 n6 on", len(reactions))
	}
	flinch := func() bool {
		e20 := comp.Running(0xE20)
		if e20 == nil {
			return false
		}
		for _, s := range e20.States() {
			if s.Node.Pos == 11 && s.Active {
				return true
			}
		}
		return false
	}
	if flinch() {
		t.Fatal("the flinch is on before any hit")
	}
	at := comp.World.Position(body.ID)
	if a.m.combat.ExplodeTagged(p, combat.Vec{at.X, at.Y + 1, at.Z}, func(float64) float64 { return 50 }, 3, nil) != 1 {
		t.Fatal("the blast hit nothing")
	}
	a.run(0.05)
	if !flinch() {
		t.Error("a hit of 50 did not begin 0xE20 n11, the flinch")
	}
}
