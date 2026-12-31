// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

func TestUprisingSlicerPackageReachesTheHostedPayload(t *testing.T) {
	a, _ := uprisingBench(t)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	var runner *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Comp.Running(0xD57) != nil {
			runner = r
			break
		}
	}
	if runner == nil {
		t.Fatal("the original payload has no D57 graph")
	}
	payload := runner.Entity()
	subject, known := runner.CombatSubject()
	if !known || subject.Vitals.Total() != 10000 {
		t.Fatal("the original payload has no full health pool")
	}
	id, ok := a.m.madeSet().MakeEntity(nodes.Making{Definition: 0x0400000000001842,
		Maker: GameModeEntity, HasTeam: true, Team: 1, Position: expr.Vec3{X: -120, Z: -100}})
	if !ok {
		t.Fatal("the original Slicer was not made")
	}
	a.step()
	e := a.m.made.Get(id)
	if e == nil || e.Component() == nil {
		t.Fatal("the original Slicer has no statescript")
	}
	inst := e.Component().Running(0xD7E)
	if inst == nil {
		t.Fatal("the Slicer's original beam graph is missing")
	}
	// Isolate the original timed package after its targeting branch chose
	// an entity. Use the graph's own damage initializer.
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 54}, true, expr.Entity{ID: payload})
	profile, err := a.m.deps.Graphs.AIDifficultyProfile(e.Definition, e.AIDifficulty)
	if err != nil {
		t.Fatal(err)
	}
	damagePerSecond := profile[0x0D80000000001961]
	if damagePerSecond <= 0 {
		t.Fatal("the original AI profile has no beam damage value")
	}
	inst.RunNode(inst.Graph.Node(55), nil)
	if got := expr.Float(inst.Context(nil).Var(expr.InstanceScope, 2305)); got != damagePerSecond {
		t.Fatalf("D7E beam initializer gave %g, want AI profile damage %g", got, damagePerSecond)
	}
	beam := inst.NodeState(inst.Graph.Node(10))
	if beam == nil {
		t.Fatal("the original beam has no ModifyHealth state")
	}
	started := beam.Now()
	beam.Begin(0)
	for range 32 {
		a.step()
	}
	beam.End(false)
	elapsed := float64(beam.Now()-started) / 1000
	wantDamage := damagePerSecond * elapsed
	gotDamage := 10000 - subject.Vitals.Total()
	if wantDamage <= 0 || math.Abs(gotDamage-wantDamage) > 0.001 {
		t.Fatalf("D7E beam dealt %g in %gs, want %g from the authored %g damage per second", gotDamage, elapsed, wantDamage, damagePerSecond)
	}
	t.Logf("D7E beam dealt %g in %gs at authored %g damage per second", gotDamage, elapsed, damagePerSecond)

	// Isolate the death transition by leaving the payload below one beam update.
	if !a.m.scriptHealth(payload, 1-subject.Vitals.Total()) {
		t.Fatal("could not prepare the original payload pool for the lethal tick")
	}
	beam.Begin(0)
	a.run(0.3)
	if !runner.Dead || subject.Vitals.Total() != 0 || subject.Vitals.Killer != id {
		t.Fatalf("payload after lethal D7E update: dead %v, health %g, killer %X, want Slicer %X",
			runner.Dead, subject.Vitals.Total(), subject.Vitals.Killer, id)
	}
	a.run(5)
	if team, named := a.m.wonBy(); !a.m.over() || a.m.stage() != 3 || !named || team != 1 {
		t.Fatalf("authored D57 loss: over %v, stage %d, winner %d (%v)", a.m.over(), a.m.stage(), team, named)
	}
}
