// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

func heldMadePath(t testing.TB) (*Match, *entities.Entity, *int) {
	t.Helper()
	a := newBenchCard(t, practice([2]int{1, 1}), 7, serverOnly(nil))
	m := a.m
	id, ok := m.madeSet().MakeEntity(nodes.Making{Definition: 0x040000000000184A, Maker: GameModeEntity, HasTeam: true, Team: 1})
	if !ok {
		t.Fatal("could not create the Nulltrooper")
	}
	pawn := m.made.Get(id)
	if pawn.Mover() == nil {
		t.Fatal("Nulltrooper has no mover")
	}
	engine, _, ok := m.made.AIOf(id)
	if !ok {
		t.Fatal("Nulltrooper has no AI controller")
	}
	move := [3]int{1000, 0, 0}
	engine.Request(nodes.AIState{Key: move, Kind: m.deps.Names.AI().Move}, true)
	engine.Request(nodes.AIState{Key: [3]int{1000, 1, 0}, Class: "STUStatescriptStatePathGoal_DistanceEnvelope"}, true)
	var reservationReads int
	engine.Request(nodes.AIState{
		Key: [3]int{1000, 2, 0}, Class: "STUStatescriptStateSpatialRegistryReservation",
		Read: func(string, int, expr.Value) expr.Value { return float64(0) },
		ReadIn: func(_, field string) expr.Value {
			reservationReads++
			if field == "m_position" {
				return expr.Vec3{}
			}
			return float64(1)
		},
	}, true)
	m.madeGoals = map[uint32]*madeGoal{id: {tick: m.tick, move: move, point: pawn.Mover().Position, ok: true}}
	return m, pawn, &reservationReads
}

func TestAHeldMadePathSkipsReadingUnusedReservations(t *testing.T) {
	m, pawn, reads := heldMadePath(t)
	var cmd commands.Command
	allocs := testing.AllocsPerRun(30, func() {
		if got := m.madeAIMoveCommand(pawn, cmd); got != cmd {
			t.Fatalf("arrived at the held goal but sent movement %+v", got)
		}
	})
	if *reads != 0 || allocs > 1 {
		t.Errorf("held path read reservations %d times and allocated %.0f times per command", *reads, allocs)
	}
}

func BenchmarkHeldMadePath(b *testing.B) {
	m, pawn, _ := heldMadePath(b)
	b.ReportAllocs()
	for b.Loop() {
		m.madeAIMoveCommand(pawn, commands.Command{})
	}
}

func TestAMadePawnReportsEachFailedDestinationSearch(t *testing.T) {
	m, pawn, _ := heldMadePath(t)
	engine, _, _ := m.made.AIOf(pawn.ID)
	names := m.deps.Names.AI()
	engine.Request(nodes.AIState{Key: m.madeGoals[pawn.ID].move, Kind: names.Move, Event: func(int) {}}, true)
	delete(m.madeGoals, pawn.ID)
	engine.Request(nodes.AIState{Key: [3]int{1000, 3}, Kind: names.AtTarget, Fields: map[string]expr.Value{
		names.AtTargetPlace: expr.Vec3{X: 2},
	}}, true)
	engine.Request(nodes.AIState{Key: [3]int{1000, 1}, Class: "STUStatescriptStatePathGoal_DistanceEnvelope", Fields: map[string]expr.Value{
		"envelopeCenterWS": expr.Vec3{}, "envelopeMin": 3, "envelopeMax": 999, "rejectOutsideEnvelope": true,
	}}, true)
	start := m.tick
	for _, step := range []struct{ tick, failures int }{{0, 1}, {1, 1}, {62, 1}, {63, 2}} {
		m.tick = start + step.tick
		m.madeAIMoveCommand(pawn, commands.Command{})
		if find, follow := engine.PathFailures(); find != step.failures || follow != 0 {
			t.Errorf("tick %d: failures %d/%d, want %d/0", step.tick, find, follow, step.failures)
		}
	}
}

func TestAMadePawnReportsAStallOnItsLastWaypoint(t *testing.T) {
	m, pawn, _ := heldMadePath(t)
	engine, _, _ := m.made.AIOf(pawn.ID)
	g := m.madeGoals[pawn.ID]
	engine.Request(nodes.AIState{Key: g.move, Kind: m.deps.Names.AI().Move, Event: func(int) {}}, true)
	g.point[0] += 10
	at := pawn.Mover().Position
	d := &botDrive{keepWay: true, goal: g.point, way: [][3]float64{at}, bestTick: m.tick, planned: m.tick}
	m.madeAIWalks = map[uint32]*botDrive{pawn.ID: d}
	m.tick += driveStuck
	m.madeAIMoveCommand(pawn, commands.Command{})
	if find, follow := engine.PathFailures(); find != 0 || follow != 1 || d.skip {
		t.Errorf("stalled on last waypoint: failures %d/%d, skip %v", find, follow, d.skip)
	}
}
