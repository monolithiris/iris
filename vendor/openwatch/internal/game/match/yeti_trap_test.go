// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

const (
	yetiTrapVolley = 0x11F3 // the mode's swap for Mei's Blizzard (0x112A n203 ManageScripts 0x64A -> 0x11F3)
	yetiTrapScript = 0x11F2 // the trap's own graph: 0x11F3 n6's m_projectileSpawn.m_playScriptOnSpawnedEntity
	yetiTrapDef    = 0x1FEF // the trap's definition: 0x11F3 n6's m_projectileSpawn.m_entityDefinition
	yetiTrapAura   = 0x04A00000000002E3
	yetiCatcher    = 0x0D80000000003295
)

// In Yeti Hunter Mei's ultimate is the mode's trap (0x11F3, swapped onto her body by 0x112A n203; n3 starts on logical button 37
// with her charge full, its m_startCondition). Its volley n6 leaves entity 0x1FEF where it lands and plays 0x11F2 on it
// (m_projectileSpawn.m_playScriptOnSpawnedEntity = role landing_spec.script, read by projectiles.LandingOf and run by
// Match.landing as the made entity's extra script, landing.go). 0x11F2 n86 is Yeti Catcher's criterion (0x3295) for the trap's
// master. The same reader serves every volley with the field: 0x56 n1, Graviton Surge 0x25F n1, Steel Trap 0x9BA n7, Orisa's
// barrier 0xBD7 n1, 0x16DA n36, 0x1761 n21, 0x2535 n0 (0x16C5 n3 names no graph).
// Node 2 detects the Yeti within one meter. Nodes 3 and 5 deal damage and apply the capture aura.
func TestYetiHuntersMeiTrapRunsItsGraphOnTheTrap(t *testing.T) {
	t.Parallel()
	a, yeti, mei := yetiDuel(t)
	a.run(12) // 0x11F3 n18: its cooldown, 10 s from its start
	if mei.bodyScript.Comp.Running(yetiTrapVolley) == nil {
		t.Fatalf("0x11F3 not on Mei's body in play (stage %d)", modeStage(a))
	}
	findTrap := func() *entities.Entity {
		for _, e := range a.m.made.Entities() {
			if e.Definition&0xFFFF == yetiTrapDef && !e.Gone() {
				return e
			}
		}
		return nil
	}
	const floorHeight = -92
	a.m.base = collision.FlatWorld(floorHeight, 400)
	yetiAt, meiAt := [3]float64{-192, floorHeight, 8}, [3]float64{-192, floorHeight, 0}
	a.onTick = func() {
		yeti.mover.Relocate(yetiAt)
		mei.mover.Relocate(meiAt)
	}
	a.run(0.2)
	target := yetiAt
	target[1] += 1.6
	yaw, pitch := aimFromEye(mei, target)
	cost := mei.bodyScript.UltCost()
	if cost <= 0 || ultCharge(mei.bodyScript) >= cost {
		t.Fatalf("Mei starts with %.1f of %.1f trap charge, want an unfilled meter", ultCharge(mei.bodyScript), cost)
	}
	for end := a.now + 24; a.now < end && ultCharge(mei.bodyScript) < cost; {
		a.press(mei, btnSecondary, 65, 65, yaw, pitch)
		if a.m.over() {
			t.Fatal("the hunt ended while Mei charged the trap")
		}
	}
	if got := ultCharge(mei.bodyScript); got < cost {
		t.Fatalf("Mei's secondary fire charged %.1f of %.1f needed for the trap", got, cost)
	}

	yetiAt[0] += 12
	a.run(0.5)
	a.press(mei, btnUltimate, 2, 30, 0, 2000)
	trap := findTrap()
	for end := a.now + 6; a.now < end && trap == nil; trap = findTrap() {
		a.press(mei, 0, 0, 30, 0, 2000)
	}
	if trap == nil {
		t.Fatal("Mei's trap volley left no 0x1FEF")
	}
	if trap.Component() == nil || trap.Component().Running(yetiTrapScript) == nil {
		t.Fatal("the trap 0x1FEF does not run 0x11F2")
	}
	inst := trap.Component().Running(yetiTrapScript)
	detector := inst.Graph.Node(2).State
	waitArchives(t, a, 6, func() bool {
		s := inst.MadeState(detector)
		return s != nil && s.Active
	}, "Mei's trap to arm")

	landing := [3]float64{trap.Position.X, trap.Position.Y, trap.Position.Z}
	yetiAt = landing
	yetiAt[0] += 3
	beforeHealth, beforeDamage := healthNow(a, yeti), mei.stats.Value(guidname.StatHeroDamage)
	a.run(0.4)
	if got := healthNow(a, yeti); got != beforeHealth {
		t.Fatalf("the Yeti outside the trap at %v lost health: %.1f -> %.1f", landing, beforeHealth, got)
	}
	for _, p := range a.m.TakeProgress() {
		if slices.Contains(p.Criteria, yetiCatcher) {
			t.Fatal("the trap reported Yeti Catcher before the Yeti entered its radius")
		}
	}

	caught := func() bool {
		for _, aura := range yeti.bodyScript.Comp.Auras() {
			if aura.Aura == yetiTrapAura && aura.Owner == trap.ID {
				return true
			}
		}
		return false
	}
	yetiAt = landing
	waitArchives(t, a, 1, caught, "the trap's capture aura on the Yeti")
	a.run(0.3)
	if got := healthNow(a, yeti); got >= beforeHealth {
		t.Fatalf("the trap held the Yeti at %.1f health without damaging him", got)
	}
	if got := mei.stats.Value(guidname.StatHeroDamage); got <= beforeDamage {
		t.Fatal("the trap's damage gave Mei no credit")
	}
	awards := 0
	for _, p := range a.m.TakeProgress() {
		if slices.Contains(p.Criteria, yetiCatcher) {
			if p.Account != mei.account || p.Card != a.m.card {
				t.Fatalf("the trap reported Yeti Catcher for account %d on card %X", p.Account, p.Card)
			}
			awards++
		}
	}
	if awards != 1 {
		t.Fatalf("the trap reported Yeti Catcher %d times, want one", awards)
	}
	a.run(4)
	if caught() {
		t.Fatal("the trap still holds the Yeti after its four-second capture")
	}

	a.onTick = nil
	if !a.m.scriptHealthFrom(yeti.body, mei.body, -10000, true) {
		t.Fatal("could not deal the last damage to the Yeti")
	}
	a.run(0.5)
	if got := expr.Int(modeVar(a.m.modePlay.mode, 4913)); got != 1 {
		t.Fatalf("lost %d Yeti lives, want 1", got)
	}
	yetiCheckResult(t, a, mei, yeti)
}
