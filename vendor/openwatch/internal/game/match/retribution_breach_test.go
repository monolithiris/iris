// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches: the objective graph's phases not starting on the mission's start (0x85A), the breach prompt (0x144E, placeable 2580)
// not putting its interact state 0x144F on a player by it, a press not placing the device (the objective 0x1424 completes and the
// phase "Survive Until the Breach" 0x1428 follows), the full charge not going on to "Head to the Extraction Point" (0x14D9), or a
// later phase not following its completion.
func TestRetributionsBreachIsPlacedByInteractAndThePhasesFollow(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	a.live(2, p)
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	phase := func() int { return expr.Int(obj.FindVar(expr.InstanceScope, archives.PhaseVar, false).Value()) }
	if a.m.mode.Comp.Running(0x1424) == nil || phase() != archives.PhaseBreach {
		t.Fatal("the breach objective 0x1424 does not run at the mission's start")
	}
	p.mover.Position = [3]float64{-91, 3.15, -100.5} // by the prompt
	a.live(2, p)
	if p.bodyScript.Comp.Running(0x144F) == nil {
		t.Fatal("the prompt put no interact state on the player by it")
	}
	for i := 0; i < 3; i++ {
		frame := commandsOf(p) + 1
		at := p.mover.Position
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = at
		a.run(0.016)
	}
	a.live(2, p) // round 39: each completed part holds 0.5 s (nodes.completionHold), the breach's two nest
	if phase() != archives.PhaseArming || a.m.mode.Comp.Running(0x1428) == nil {
		t.Fatalf("after the press: phase %d, 0x1428 %v", phase(), a.m.mode.Comp.Running(0x1428) != nil)
	}
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: archives.ChargeVar}, true, 1.0) // the charge full
	a.live(3, p)
	if phase() != archives.PhaseRendezvous || a.m.mode.Comp.Running(0x14D9) == nil {
		t.Fatalf("after the charge: phase %d, 0x14D9 %v", phase(), a.m.mode.Comp.Running(0x14D9) != nil)
	}
	p.mover.Position = [3]float64{174.9, -1.2, -20.6} // the rendezvous (zone 0x14D4)
	a.live(3, p)
	if phase() < archives.PhaseHold {
		t.Fatalf("at the rendezvous: phase %d", phase())
	}
	// the hold ends with director 2195's last fight (0x1429 "FightSurvivalComplete - FightLull"), which the whole-route test plays;
	// here the objective graph is put at its dropship phase as its checkpoint message does (ASSISTED: jumpToPhase)
	a.jumpToPhase(archives.PhaseDropship)
	a.live(1, p)
	if phase() != archives.PhaseDropship || a.m.mode.Comp.Running(0x1458) == nil {
		t.Fatalf("after the hold: phase %d, 0x1458 %v", phase(), a.m.mode.Comp.Running(0x1458) != nil)
	}
	p.mover.Position = aboard
	a.live(30, p)
	if team, named := a.m.wonBy(); !a.m.over() || !named || team != 0 {
		t.Fatalf("at the dropship: phase %d, over %v, winner %d %v", phase(), a.m.over(), team, named)
	}
}
