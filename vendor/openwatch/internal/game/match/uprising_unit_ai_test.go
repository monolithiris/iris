// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

const (
	eradicatorBody uint64 = 0x0400000000001775
	or14Body       uint64 = 0x0400000000001498
	or14Controller uint64 = 0x040000000000196C
)

// makeEnemy makes a team 1 unit in front of the player and returns its pawn and controller.
func makeEnemy(t *testing.T, a *bench, p *Player, body, controller uint64) (pawn, unit *entities.Entity) {
	t.Helper()
	feet := p.mover.Position
	id, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: body, Controller: controller, Maker: GameModeEntity,
		HasTeam: true, Team: 1, Position: expr.Vec3{X: feet[0] + 8, Y: feet[1], Z: feet[2]}})
	if !ok {
		t.Fatalf("could not make %X", body)
	}
	pawn = a.m.madeSet().Get(id)
	for e := range a.m.madeSet().Each() {
		if e.Pawn == id {
			unit = e
		}
	}
	if pawn == nil || unit == nil {
		t.Fatalf("%X made no controller", body)
	}
	return pawn, unit
}

// Catches: an Eradicator that stood with its perception suspended: 0xD9F n13 tests #8396, whose true comes only from the graph's own
// public schema, and a made controller's instances started without their schema's values.
func TestAMadeControllerStartsWithItsGraphsSchemaValues(t *testing.T) {
	a, p := uprisingBench(t)
	_, controller := makeEnemy(t, a, p, eradicatorBody, 0)
	inst := controller.Script().Comp.Running(0xD9F)
	if inst == nil {
		t.Fatal("0xD9F is not running on the controller")
	}
	if !expr.Truthy(inst.Context(nil).Var(expr.InstanceScope, 8396)) {
		t.Fatal("0xD9F's #8396 is false; its public schema says true")
	}
}

// Catches: the OR14's fire and ability buttons, pressed by STUStatescriptStateAIPressButton (0xDEE), never reaching its pawn.
func TestAnOR14PressesAButtonOnItsPawnOnceItHoldsATarget(t *testing.T) {
	a, p := uprisingBench(t, true)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	pawn, unit := makeEnemy(t, a, p, or14Body, or14Controller)
	for waited := 0; waited < 240; waited++ {
		a.run(0.25)
		if _, target, _ := a.m.madeSet().FireSlot(unit); target != 0 && len(pawn.ButtonsHeld()) > 0 {
			return
		}
	}
	t.Fatalf("no button on the OR14's pawn in 60 s (held %v)", pawn.ButtonsHeld())
}

// Catches: an Eradicator that never took a target or fired, because 0xD9F n29 leaves its reach unset (driver.engageReach).
func TestAnEradicatorEngagesThePlayerInFrontOfIt(t *testing.T) {
	a, p := uprisingBench(t, true)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	pawn, unit := makeEnemy(t, a, p, eradicatorBody, 0)
	for waited := 0; waited < 240; waited++ {
		a.run(0.25)
		_, _, fired := a.m.combat.LastWeaponSound(pawn.ID)
		if _, target, _ := a.m.madeSet().FireSlot(unit); target == p.body && fired {
			return
		}
	}
	_, target, _ := a.m.madeSet().FireSlot(unit)
	t.Fatalf("after 60 s: no confirmed volley at player %X, last target %X", p.body, target)
}

func TestAnEradicatorStartsWithItsAuthoredBarrier(t *testing.T) {
	a, p := uprisingBench(t)
	first, _ := makeEnemy(t, a, p, eradicatorBody, 0)
	a.run(0.2)
	second, _ := makeEnemy(t, a, p, eradicatorBody, 0)
	a.run(0.2)
	shields := map[uint32]float64{}
	for _, e := range a.m.madeSet().Entities() {
		if e.Definition == 0x0400000000001941 {
			shields[e.Maker] = e.PoolsNow()[0]
		}
	}
	if shields[first.ID] != 800 || shields[second.ID] != 800 {
		t.Fatalf("two Eradicators should keep independent 800 HP barriers, got %v", shields)
	}
}

func TestAnEradicatorSendsItsHealthPlate(t *testing.T) {
	a, p := uprisingBench(t)
	view := viewOf(t, a, p)
	stream := newClientCopies(t, a, p, nil)
	pawn, _ := makeEnemy(t, a, p, eradicatorBody, 0)
	for range 120 {
		a.step()
		stream.apply()
	}
	const plateGraph, forcedState = 0xD24, 57
	inst := pawn.Component().Running(plateGraph)
	if inst == nil {
		t.Fatal("the Eradicator did not start its health plate graph")
	}
	if server, client := runtime.NodeStateIsOn(inst, inst.Graph.States[forcedState]), view.State(pawn.ID, plateGraph, forcedState); !server || !client {
		t.Fatalf("the Eradicator's forced health plate state: server=%v, client=%v", server, client)
	}
	vitals := a.m.combat.Vitals(pawn.ID)
	if vitals == nil || !a.m.scriptHealth(pawn.ID, -20) {
		t.Fatal("could not damage the Eradicator's body")
	}
	a.run(0.25)
	if now, most, known := view.Health(pawn.ID); !known || now != vitals.Total() || most-now != 20 {
		t.Fatalf("health on client = %g/%g (known=%v), health on server = %g after 20 damage", now, most, known, vitals.Total())
	}
}

func TestAnEradicatorRestoresItsBarrierAfterASpawnInterruption(t *testing.T) {
	a, p := uprisingBench(t)
	pawn, _ := makeEnemy(t, a, p, eradicatorBody, 0)
	a.step()
	comp := pawn.Component()
	spawn := comp.Running(0xE62)
	if spawn == nil {
		t.Fatal("the original spawn graph is missing")
	}
	// The arrival clip owns this stack entry while it suppresses abilities.
	arrivalLock := spawn.NodeState(spawn.Graph.Node(67))
	arrivalLock.Begin(0)
	a.step()
	arrivalLock.End(false)
	a.run(0.25)
	for e := range a.m.madeSet().Each() {
		if e.Maker == pawn.ID && e.Definition == 0x0400000000001941 && e.PoolsNow()[0] == 800 {
			return
		}
	}
	inst := comp.Running(0xDD3)
	t.Fatalf("spawn interruption left no shield: meter=%v broken=%v", inst.Context(nil).Var(expr.InstanceScope, 586), inst.Context(nil).Var(expr.EntityScope, 9928))
}

func TestEradicatorBarrierSharesItsShootersTeam(t *testing.T) {
	a, p := uprisingBench(t, true)
	for waited := 0.0; waited < 140 && !p.hasBody; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	pawn, _ := makeEnemy(t, a, p, eradicatorBody, 0)
	a.run(0.25)
	for e := range a.m.madeSet().Each() {
		if e.Maker != pawn.ID || e.Definition != 0x0400000000001941 {
			continue
		}
		world := searchWorld{a.m}
		caster, _ := world.Facts(pawn.ID)
		barrier := a.m.castFacts(world, e)
		const projectileFilter = 0x0690000000000002
		if caster.Team != barrier.Team || a.m.castResultMade(projectileFilter, e.Definition, caster, barrier) != 0 {
			t.Fatalf("caster team %d, barrier team %d: its own barrier blocks shots", caster.Team, barrier.Team)
		}
		if enemy, ok := world.Facts(p.body); !ok || a.m.castResultMade(projectileFilter, e.Definition, enemy, barrier) == 0 {
			t.Fatal("the barrier also lets hostile shots pass")
		}
		return
	}
	t.Fatal("no Eradicator barrier")
}

func TestAnEradicatorCanShootPastItsRaisedBarrier(t *testing.T) {
	a, p := uprisingReinhardt(t)
	p.mover.Relocate([3]float64{-65.99, 0, 2.79})
	pawn, _ := makeEnemy(t, a, p, eradicatorBody, 0)
	for until := a.now + 12; a.now < until; {
		a.run(0.25)
		if a.m.combat.DamageFrom(p.body, pawn.ID) == 0 {
			continue
		}
		for barrier := range a.m.madeSet().Each() {
			if barrier.Maker == pawn.ID && barrier.Definition == 0x0400000000001941 && barrier.PoolsNow()[0] == 800 {
				return
			}
		}
		t.Fatal("the Eradicator only hit once its barrier was gone or damaged")
	}
	_, _, fired := a.m.combat.LastWeaponSound(pawn.ID)
	t.Fatalf("the Eradicator did not hit the player with its original volley (fired %v, pawn %v, player %v)", fired, pawn.Position, p.feet())
}

func TestDestroyingAnEradicatorBarrierTriggersTheBrokenArm(t *testing.T) {
	a, p := uprisingBench(t)
	pawn, _ := makeEnemy(t, a, p, eradicatorBody, 0)
	breakEradicatorBarrier(t, a, pawn)
}

func breakEradicatorBarrier(t *testing.T, a *bench, pawn *entities.Entity) {
	t.Helper()
	a.run(0.25)
	var barrier *entities.Entity
	for e := range a.m.madeSet().Each() {
		if e.Maker == pawn.ID && e.Definition == 0x0400000000001941 {
			barrier = e
			break
		}
	}
	if barrier == nil || barrier.PoolsNow()[0] != 800 {
		t.Fatal("the Eradicator did not create its barrier")
	}
	pool := a.m.combat.Vitals(barrier.ID)
	if pool == nil || pool.Damage(800) != 800 {
		t.Fatal("could not deplete the barrier pool")
	}
	a.run(0.5)
	broken := pawn.Script().Comp.EntityVar(9928, false) // E75 sets this after the DD3 barrier break signal.
	if broken == nil || !expr.Truthy(broken.Value()) {
		t.Fatalf("barrier health is %v, dead=%v, gone=%v; E75 did not set the broken-arm state", barrier.PoolsNow(), barrier.Died(), barrier.Gone())
	}
}

func TestEradicatorBarrierReadsModeSettings(t *testing.T) {
	a, p := uprisingBench(t)
	pawn, _ := makeEnemy(t, a, p, eradicatorBody, 0)
	a.run(0.25)
	for e := range a.m.madeSet().Each() {
		if e.Maker != pawn.ID || e.Definition != 0x0400000000001941 {
			continue
		}
		inst := e.Component().Running(0xDD0)
		if inst == nil {
			t.Fatal("the shield's original graph is missing")
		}
		condition := data.Obj(inst.Graph.Node(30).Field("m_condition"))
		vars := data.Lst(condition["m_configVars"])
		if len(vars) != 1 || expr.ToEntity(inst.Evaluate(vars[0], nil)) != GameModeEntity {
			t.Fatal("the shield's graph cannot read the mode settings entity")
		}
		return
	}
	t.Fatal("no Eradicator barrier")
}
