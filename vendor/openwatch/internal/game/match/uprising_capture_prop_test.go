// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

func TestUprisingCapturePropRunsItsOriginalAttachment(t *testing.T) {
	a, p := uprisingBench(t)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	a.run(0.5)
	v := a.m.mode.Comp.EntityVar(7595, false)
	if v == nil || !p.hasBody {
		t.Fatal("the original first objective did not start")
	}
	terminal := a.m.objects.Runner(expr.ToEntity(v.Value()))
	if terminal == nil || terminal.Comp.Running(0xD56) == nil {
		t.Fatal("the original terminal has no capture graph")
	}
	// Isolate the authored capture-entry interaction.
	p.mover.Relocate(terminal.Position)
	a.run(0.5)
	for _, e := range a.m.madeSet().Entities() {
		if e.Definition != 0x0400000000001ACB || e.Gone() {
			continue
		}
		comp := e.Component()
		if comp == nil || comp.Running(0xEC1) == nil {
			t.Fatal("the original capture prop did not receive its authored script")
		}
		for _, attach := range nodes.ActiveAttachments(comp) {
			if attach.Parent == terminal.Entity() {
				return
			}
		}
		t.Fatal("the capture prop is missing its authored attachment to the terminal")
	}
	t.Fatal("the original capture prop was not made as a script host")
}

func TestUprisingTerminalCountsThePlayersInsideItsArea(t *testing.T) {
	a, p := uprisingBench(t, true)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	a.run(0.5)
	active := a.m.mode.Comp.EntityVar(7595, false)
	if active == nil || !p.hasBody {
		t.Fatal("the original first objective did not start")
	}
	terminal := a.m.objects.Runner(expr.ToEntity(active.Value()))
	if terminal == nil || terminal.Comp.Running(0xD56) == nil {
		t.Fatal("the first terminal has no capture graph")
	}
	area := terminal.Comp.Running(0xD56).FindVar(expr.InstanceScope, 9808, false)
	if area == nil {
		t.Fatal("the first terminal has no authored capture area")
	}
	const captureProgress = 154
	progress := func() float64 {
		if v := terminal.Comp.EntityVar(captureProgress, false); v != nil {
			return expr.Float(v.Value())
		}
		return 0
	}
	// D56 n0 requires the player team's bit. Place a living enemy inside
	// the same capture area, then move a player into it without killing it.
	pawn, _ := makeEnemy(t, a, p, 0x040000000000184A, 0)
	pawn.Mover().Relocate(terminal.Position)
	a.run(0.25)
	if got := progress(); got != 0 {
		t.Fatalf("enemy alone advanced the terminal to %g", got)
	}
	at := terminal.Position
	at[0] += 0.9
	p.mover.Relocate(at)
	for until := a.now + 5; a.now < until && progress() == 0; {
		a.step()
	}
	inside, known := a.m.inArea(pawn.ID, expr.ToEntity(area.Value()))
	if got := progress(); got <= 0 || pawn.Died() || !known || !inside {
		t.Fatalf("terminal progress %g with player and living enemy nearby; enemy at %v", got, pawn.Position)
	}
}
