// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
)

// The tutorial's locks on its player's hero (0xB40 holds them on the body, 0xB41 hides the ability HUD on the mode entity) and the
// door on its jump's ledge (placeable 208, graph 0x42, opened by 0xB56 n461 and shut by 0xB57 n1122).
const (
	disableAbilities = 0x1880 // TutorialDisableAbilities, held by 0xB40 n113 until 0x510 (0xB58 n26)
	ledgeDoor        = 208
)

// The ability graphs of the hero the tutorial plays: Sprint, Biotic Field, the rifle with Helix Rockets, Tactical Visor.
var abilityGraphs = []int{0x255, 0x257, 0x254, 0x259}

// presenterOn reports whether a graph of the player's body shows one of its HUD screens.
func presenterOn(p *Player, graph int, uid int) bool {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index != graph {
			continue
		}
		for _, s := range inst.States() {
			if s.Active && s.Node.Class == "STUStatescriptStateUXPresenter" && (uid < 0 || s.Node.UID == uid) {
				return true
			}
		}
	}
	return false
}

// abilityOn reports whether a graph of the player's body runs its ability state.
func abilityOn(p *Player, graph int) bool {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index != graph {
			continue
		}
		for _, s := range inst.States() {
			if s.Active && s.Node.Class == "STUStatescriptStateAbility" {
				return true
			}
		}
	}
	return false
}

// holdForward sends n commands with the buttons held, running forward.
func (a *bench) holdForward(p *Player, buttons, n int) {
	frame := p.lastCommand.Frame
	for i := 0; i < n; i++ {
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: buttons, Forward: 127, Subframe: commands.NoSubframe}})
		a.run(0.016)
	}
}

func ammo(p *Player) any {
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index == 0x254 {
			if v := inst.FindVar(0, ammoInClip, false); v != nil {
				return v.Value()
			}
		}
	}
	return nil
}

// Until the ability step the player's abilities are locked and their HUD hidden: each ability graph shows its HUD only while the
// mode entity's 0x171C, 0x171D, 0x171E (and the ultimate's) are false, which 0xB41 sets true at the start (n16 to n28) and 0xB58
// clears (n15, n1295, n910, n212); the body reads them as the game mode's settings (0x255 n127). Sprint does not run while 0xB40
// holds TutorialDisableAbilities, and the rifle does not fire before the weapon step (0xB40 n99 holds its button, released by
// 0x50F, 0xB57 n873). At the ability step (4) Sprint's HUD shows and Sprint runs.
func TestTheTutorialLocksItsHerosAbilitiesAndRifleUntilItsSteps(t *testing.T) {
	t.Parallel()
	a, p := tutorialBench(t)
	a.play(p, 0, 5)
	for _, g := range abilityGraphs {
		uid := -1
		if g == 0x254 {
			uid = 338 // Helix Rockets' screen (n698); the rifle's ammo screen stays
		}
		if presenterOn(p, g, uid) {
			t.Errorf("graph %04X shows its HUD at step 1", g)
		}
	}
	a.holdForward(p, btnShift, 30)
	if abilityOn(p, 0x255) {
		t.Fatal("Sprint runs at step 1")
	}
	before := ammo(p)
	a.holdForward(p, btnPrimary, 60)
	if got := ammo(p); got != before {
		t.Fatalf("the rifle fired at step 1: ammo %v, then %v", before, got)
	}
	a.m.mode.Comp.Set(tutorialPhaseVar, 4)
	a.play(p, 0, 3)
	if !presenterOn(p, 0x255, -1) {
		t.Fatal("Sprint's HUD is hidden at the ability step")
	}
	a.holdForward(p, btnShift, 30)
	if !abilityOn(p, 0x255) {
		t.Fatal("Sprint does not run at the ability step")
	}
}

// doorOpen reports whether a swinging door's DoorState is 1.
func (g *guideBench) doorOpen(placeable int) bool {
	for _, r := range g.m.objects.Runners {
		if r.Placeable != placeable {
			continue
		}
		for _, inst := range r.Roots {
			if inst.Graph.Index == swingDoor {
				v := inst.FindVar(0, 0x192, false)
				return v != nil && expr.Int(v.Value()) == 1
			}
		}
	}
	return false
}

// The door on the jump's ledge stays shut while the player is below the ledge ("Press SPACE to jump"); it opens once he is within
// 5.5 m of the jump's area (0xB56 n389 runs 0xB5E around the marker tagged 0x2B5) and stays open until he reaches the highlighted
// area beyond it (the marker tagged 0x2A6, 0xB40 n395 within 2 m): step 3 then begins and shuts it behind him (0xB57 n1122).
func TestTheTutorialsLedgeDoorOpensAfterTheJumpAndShutsBehindThePlayer(t *testing.T) {
	t.Parallel()
	g := newGuideBench(t)
	g.until(240, "the look step ends: step 2", func() bool { return g.phase() == 2 })
	for _, v := range movedVars {
		g.player.bodyScript.Comp.Set(v, true)
	}
	for i, spot := range followWays {
		g.until(60, "the guide blinks to follow spot "+string(rune('1'+i)), func() bool { return g.guideAt(spot) })
		g.play(g.player, 0, 2)
		g.standBeside(spot)
	}
	g.play(g.player, 0, 10) // below the ledge, the jump hint up
	if g.doorOpen(ledgeDoor) {
		t.Fatal("the ledge door opened before the jump")
	}
	g.player.mover.Relocate(jumpArea)
	g.until(10, "the ledge door opens after the jump", func() bool { return g.doorOpen(ledgeDoor) })
	g.play(g.player, 0, 15)
	if !g.doorOpen(ledgeDoor) || g.phase() != 2 {
		t.Fatalf("before the player reached the highlighted area: door open %v, step %d", g.doorOpen(ledgeDoor), g.phase())
	}
	g.player.mover.Relocate([3]float64{-45.019684, 5, 9.521404}) // the marker tagged 0x2A6
	g.until(10, "step 3 begins", func() bool { return g.phase() == 3 })
	g.until(5, "the ledge door shuts behind the player", func() bool { return !g.doorOpen(ledgeDoor) })
}
