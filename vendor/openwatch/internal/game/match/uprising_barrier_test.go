// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

func TestUprisingReinhardtsRaisedBarrierKeepsItsBodyPose(t *testing.T) {
	a, p := uprisingReinhardt(t)
	// Match the solo report's shot and facing in the first terminal street.
	p.mover.Relocate([3]float64{-65.99, 0, 2.79})
	checkUprisingShield(t, a, p)
}

func uprisingReinhardt(t *testing.T) (*bench, *Player) {
	t.Helper()
	a, p := uprisingBench(t, true)
	picked := false
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		if !picked && a.m.stage() == 1 && a.m.mode.Comp.Running(archives.MovieGraph) == nil {
			pickOnScreen(a, p, guidname.HeroReinhardt)
			picked = true
		}
		a.run(0.5)
	}
	if !p.hasBody || p.hero.Name != "Reinhardt" || p.bodyScript == nil {
		t.Fatal("the original Story line-up did not make Reinhardt")
	}
	return a, p
}

func checkUprisingShield(t *testing.T, a *bench, p *Player) {
	t.Helper()
	view := newClientCopies(t, a, p, map[uint32]uint64{p.body: p.hero.GUID})
	view.apply()
	a.onTick = view.apply
	enemy, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: 0x040000000000184A,
		Maker: GameModeEntity, HasTeam: true, Team: 1, Position: expr.Vec3{X: -74, Z: 2.56}})
	if !ok {
		t.Fatal("could not make the original Nulltrooper")
	}
	for i := 0; i < 50; i++ {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: btnSecondary,
			Yaw: -21106, Pitch: 4884, Subframe: commands.NoSubframe}})
		a.step()
	}
	teamBody := p.bodyScript.Comp.Running(0xD29)
	if teamBody == nil || teamBody.NodeState(teamBody.Graph.Node(56)) == nil || !teamBody.NodeState(teamBody.Graph.Node(56)).Active {
		t.Fatal("the original team body did not apply its alternate animation set")
	}
	pose := a.m.entityPose(p.body)
	if pose.set != 0x0040000000000044 {
		t.Errorf("the raised barrier uses set %X clip %X, want Reinhardt's body locomotion set 44", pose.set, pose.clip)
	}
	const shotFilter = 0x0690000000000002
	from := combat.Vec{-73.95, 1.34, 2.56}
	ray := combat.Vec{0.998216, 0.051126, 0.030826}
	for _, target := range (arena{m: a.m}).MadeTargets(shotFilter, enemy) {
		e := a.m.made.Get(target.Entity)
		if e == nil || e.Definition != 0x040000000000011A {
			continue
		}
		// The live replay first met Reinhardt in the 6.4–7.2 m step.
		if dist, _, met := target.TraceGrown(from, ray, 7.2, 0); !met {
			t.Errorf("the original projectile line reaches Reinhardt's body before his raised shield (hit %v at %g)", met, dist)
		}
		barrierBefore := e.PoolsNow()[0]
		bodyBefore := a.m.combat.VitalsOf(p).Total()
		for range 100 {
			p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: btnSecondary,
				Yaw: -21106, Pitch: 4884, Subframe: commands.NoSubframe}})
			a.step()
			if e.PoolsNow()[0] < barrierBefore {
				if got := a.m.combat.VitalsOf(p).Total(); got != bodyBefore {
					t.Fatalf("the blocked shot also hurt Reinhardt: %.0f -> %.0f", bodyBefore, got)
				}
				for range 10 {
					p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: btnSecondary,
						Yaw: -21106, Pitch: 4884, Subframe: commands.NoSubframe}})
					a.step()
				}
				barrier := p.bodyScript.Comp.Running(0x95)
				if barrier == nil {
					t.Fatal("Reinhardt's barrier graph stopped")
				}
				meter := barrier.FindVar(expr.InstanceScope, 586, false)
				if meter == nil || expr.Float(meter.Value()) >= barrierBefore {
					t.Fatalf("the barrier's HUD input stayed full while its pool fell to %v", e.PoolsNow())
				}
				if client := view.bodies[p.body]; client == nil || client.Vars[[2]int{barrier.ID, 586}] == nil ||
					expr.Float(client.Vars[[2]int{barrier.ID, 586}]) >= barrierBefore {
					t.Fatalf("owner never received the decreased shield HUD value %.0f", expr.Float(meter.Value()))
				}
				return
			}
		}
		t.Fatalf("Nulltrooper fire did not reduce the shield pool (%.0f)", barrierBefore)
	}
	t.Fatal("Reinhardt's raised shield was missing from the enemy projectile filter")
}

func TestUprisingEarthshatterKnocksDownAMadeNulltrooper(t *testing.T) {
	a, p := uprisingReinhardt(t)
	p.mover.Relocate([3]float64{-65.99, 0, 2.79})
	pawn, _ := makeEnemy(t, a, p, 0x040000000000184A, 0)
	checkUprisingEarthshatter(t, a, p, pawn)
}

func TestUprisingEarthshatterKnocksDownAnEradicatorAfterItsBarrierBreaks(t *testing.T) {
	a, p := uprisingReinhardt(t)
	p.mover.Relocate([3]float64{-65.99, 0, 2.79})
	pawn, _ := makeEnemy(t, a, p, eradicatorBody, 0)
	breakEradicatorBarrier(t, a, pawn)
	checkUprisingEarthshatter(t, a, p, pawn)
}

func TestUprisingChargeCarriesAMadeNulltrooper(t *testing.T) {
	a, p := uprisingReinhardt(t)
	p.mover.Relocate([3]float64{-65.99, 0, 2.79})
	pawn, _ := makeEnemy(t, a, p, 0x040000000000184A, 0)
	// Start in the narrow pin lane. A trooper approaching from farther
	// away can enter only the wider knockback part of Charge.
	a.run(0.25)
	pawn.Mover().Relocate([3]float64{-62, 0, 2.79})
	a.step()
	from := pawn.Position
	var caught, held, carried bool
	nearest := 100.0
	var closestFrame int
	for i := range 180 {
		buttons := 0
		if i < 6 {
			buttons = btnShift
		}
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: buttons, Yaw: 16384, Subframe: commands.NoSubframe}})
		a.step()
		caught = caught || expr.ToEntity(chargeVar(p, chargeVictim)) == pawn.ID
		at := [3]float64{pawn.Position.X, pawn.Position.Y, pawn.Position.Z}
		if d := unitDist(p.feet(), at); d < nearest {
			nearest, closestFrame = d, i
		}
		_, _, _, parent, attached := a.m.attachment(pawn.Component())
		if attached && parent == p.body {
			held = true
			carried = carried || pawn.Position.X > from.X+1
		}
	}
	if !caught || !held || !carried {
		t.Fatalf("charge against Nulltrooper: caught %v, attached %v, traveled while attached %v (start %v, end %v, nearest %.2f at frame %d)",
			caught, held, carried, from, pawn.Position, nearest, closestFrame)
	}
}

func checkUprisingEarthshatter(t *testing.T, a *bench, p *Player, pawn *entities.Entity) {
	t.Helper()
	p.bodyScript.SetUltCharge(p.bodyScript.UltCost())
	for i := range 110 {
		buttons := 0
		if i < 6 {
			buttons = btnUltimate
		}
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: buttons, Yaw: 16384, Subframe: commands.NoSubframe}})
		a.step()
		if pawn.Script().Comp.Running(knockedDown) != nil {
			return
		}
	}
	t.Fatalf("Earthshatter did not start knockdown on body %X at %v", pawn.Definition, pawn.Position)
}

func TestUprisingNulltrooperLandsAfterALethalHammerSwing(t *testing.T) {
	a, p := uprisingReinhardt(t)
	p.mover.Relocate([3]float64{-65.99, 0, 2.79})
	pawn, _ := makeEnemy(t, a, p, 0x040000000000184A, 0)
	a.run(0.2)
	pawn.Mover().Relocate([3]float64{-63, 0, 2.79})
	before := pawn.PoolsNow()[0]
	if before <= 75 || !a.m.scriptHealth(pawn.ID, 40-before) {
		t.Fatalf("could not prepare a wounded Nulltrooper, pool %.0f", before)
	}
	for i := range 55 {
		if i == 20 {
			pawn.Mover().Relocate([3]float64{-63, 1, 2.79})
		}
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: btnPrimary, Yaw: 16384, Subframe: commands.NoSubframe}})
		a.step()
		if pawn.Died() {
			break
		}
	}
	if !pawn.Died() {
		t.Fatal("the hammer did not kill the wounded Nulltrooper")
	}
	if !pawn.Mover().Airborne() {
		t.Fatalf("the Nulltrooper was already grounded when the hammer killed it at %v", pawn.Position)
	}
	a.run(1)
	if pawn.Mover().Airborne() {
		t.Fatalf("the fallen Nulltrooper stayed airborne at %v", pawn.Position)
	}
}
