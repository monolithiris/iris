// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// uprisingTerminals are the three hack terminals of King's Row (Archives) in the order 0xD48 names them (#9451; tags 0x3D1,
// 0x36D, 0x36E), all of the definition 0x17B3.
var uprisingTerminals = []uint32{0x80000464, 0x800002D5, 0x80000293}

// Catches: the owner's playtest of an earlier attempt, where the first hack's marker pointed at the second terminal. The
// terminals' definition 0x17B3 has STUMovementStateComponent, so the client builds them with movement component 28 and draws
// them from its state: one sent no movement state stands at the origin, beside the second terminal (-3.8, -19.7), with the
// marker its graphs put on it. Each terminal must reach the player's client with a movement state at its own place on the map,
// in its create or a record.
func TestUprisingsTerminalsReachTheClientAtTheirPlaces(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 1, false)
	a.uprisingToPlay(players)
	a.keepAlive(players)
	a.run(3)
	if target := a.uprisingTarget(0xD48, 9451); target != uprisingTerminals[0] {
		t.Fatalf("the first hack's terminal is %08X, want %08X", target, uprisingTerminals[0])
	}
	places := map[uint32][3]float64{}
	for _, o := range a.m.mapObjects() {
		places[o.Entity()] = o.Position
	}
	for _, terminal := range uprisingTerminals {
		want, ok := places[terminal]
		if !ok {
			t.Fatalf("terminal %08X is no object of the map", terminal)
		}
		var states []world.Movement
		for _, u := range a.boxes[players[0]].entities {
			if u.Entity != terminal {
				continue
			}
			if u.Movement != nil {
				states = append(states, *u.Movement)
			}
			if u.Op == world.OpCreate && u.Build != nil {
				record, err := u.Build(0)
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := record.Bytes()
				c, err := servertest.ReadCreate(raw)
				if err != nil {
					t.Fatalf("terminal %08X's create: %v", terminal, err)
				}
				if c.Movement != nil {
					states = append(states, c.Movement.Movement)
				}
			}
		}
		if len(states) == 0 {
			t.Errorf("terminal %08X reached the client with no movement state: drawn at the origin", terminal)
			continue
		}
		for _, s := range states {
			if d := math.Hypot(s.Position[0]-want[0], s.Position[2]-want[2]); d > 0.1 {
				t.Errorf("terminal %08X is sent at %v, %.1f m from its place %v", terminal, s.Position, d, want)
			}
		}
	}
}

// Catches: the owner's playtest of an earlier attempt, where the hack's text and counter did not change as the hacks completed.
// The HUD's presenters read 0xD48's synced variables on the client's copy of the mode entity: the count of hacks done (#8940) and
// the terminal of the hack (#9451). The stock client applies no delta of an entity after one it refuses (decode.ClientBody: an
// instance named after its parent went, as a wave 0xD1C retired after its parent did), so each value must reach the player's
// client as the server has it, through the three hacks with every chunk acknowledged.
func TestUprisingsHackCountAndTerminalReachTheClient(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 1, true)
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"}) // one player holds each terminal alone
	p := players[0]
	c := viewOf(t, a, p)
	acked := 0
	ack := func() {
		box := a.boxes[p]
		for _, u := range box.entities[acked:] {
			if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
				s.Arrived(u.ChunkLast)
			}
		}
		acked = len(box.entities)
	}
	for waited := 0.0; a.m.stage() < a.m.playStage(); waited += 0.5 {
		if waited > 150 {
			t.Fatalf("the mode graph is at stage %d 150 s in", a.m.stage())
		}
		if a.m.mode.Comp.Running(0x13A6) == nil && !p.hasBody && !p.picked.IsSet() {
			if hero, ok := a.m.freeHero(p); ok {
				a.pick(p, hero.GUID)
			}
		}
		a.run(0.5)
		ack()
	}
	server := func(id int) expr.Value {
		inst := a.m.mode.Comp.Running(0xD48)
		if inst == nil {
			return nil
		}
		if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
			return v.Value()
		}
		return nil
	}
	targets, counts := map[uint32]bool{}, map[int]bool{}
	for waited := 0.0; a.uprisingStep() < uprisingDeploy; waited += 0.5 {
		if waited > 400 {
			t.Fatalf("the hacks did not end in 400 s (director at %d)", a.uprisingStep())
		}
		if at, ok := a.uprisingGoal(); ok {
			p.mover.Relocate([3]float64{at[0], at[1] + 0.5, at[2] + 1.5})
		}
		a.keepAlive(players)
		for _, u := range a.uprisingUnits() {
			if a.now-a.unitsSeen[u.ID] > uprisingFight {
				a.takeUnit(u)
			}
		}
		a.run(0.5)
		ack()
		a.run(0.5) // the chunk the acknowledgement lets go
		ack()
		waited += 0.5
		if a.m.mode.Comp.Running(0xD48) == nil {
			continue
		}
		target, count := expr.ToEntity(server(9451)), server(8940)
		if got := expr.ToEntity(c.Var(GameModeEntity, 0xD48, 9451)); got != target {
			t.Fatalf("%.0f s in: the client's terminal #9451 is %08X, the server's %08X", waited, got, target)
		}
		if count != nil {
			if got := c.Var(GameModeEntity, 0xD48, 8940); got == nil || expr.Int(got) != expr.Int(count) {
				t.Fatalf("%.0f s in: the client's count #8940 is %v, the server's %v", waited, got, count)
			}
			counts[expr.Int(count)] = true
		}
		targets[target] = true
	}
	if len(targets) != 3 || !counts[2] {
		t.Errorf("the client followed terminals %v and counts %v, want the three terminals and the count up to 2", targets, counts)
	}
}
