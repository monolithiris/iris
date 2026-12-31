// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// madeStateOn reports whether the remote state of a node of a graph runs on a made body on the server and in its client's copy.
func madeStateOn(view *clientview.Client, e *entities.Entity, graph, node int) (server, client bool) {
	inst := e.Script().Comp.Running(graph)
	if inst == nil {
		return false, false
	}
	for _, n := range inst.Graph.RemoteStates() {
		if n.Pos != node {
			continue
		}
		s := inst.MadeState(n.State)
		return s != nil && s.Active, view.State(e.ID, graph, n.State)
	}
	return false, false
}

// The Sniper at close range (the owner's L7: he saw her neither draw a pistol nor fly off). Her controller 0x1127 presses
// button 16 (n34, EQUIP WEAPON 2) when the target is nearer than #9781 (45, n61); her body's weapon manager 0x15 then sets
// #31 to 2 (n18 / n21 from #30) and plays the swap (n31 Stack, n36 Anim alias 0x0C800000000000A9), and the pistol 0x1134 runs
// its switch on global #31 == its #28 (n1): the data flow mappings n15, n17, n48 and the volley n6. All of it is the client's to
// draw from what it is told: #31 is a remote sync var of 0x15 n79 (ClientOnlySharedVars, decl 0x0D8000000000001F) and the
// states are remote. This checks that the client's copy (clientview, acknowledged chunks) holds #31 = 2, the swap's animation
// and the pistol's states while the server's do. Storm Rising, one player (god mode); ASSISTED: the player is moved to 4 m.
func TestASnipersWeaponSwapReachesHerClient(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	p := players[0]
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	a.stormToPlay(players)
	view := viewOf(t, a, p)
	box := a.boxes[p]
	a.onTick = func() {
		a.m.RemoteMovements(p)
		for _, u := range box.entities[box.acked:] {
			if s, ok := u.Stream.(interface{ Arrived(int) }); ok {
				s.Arrived(u.ChunkLast)
			}
		}
		box.acked = len(box.entities)
	}
	at := p.feet()
	unit := a.stormMake(guidname.HeroSniper, [3]float64{at[0] + 30, at[1], at[2]}, at)
	if unit == nil {
		t.Fatal("no Sniper in the card's roster")
	}
	a.run(4)
	if got := expr.Float(view.Var(unit.ID, 0, 31)); got != 1 {
		t.Fatalf("at 30 m her client holds #31 = %v, want the rifle (1)", got)
	}
	u := a.unitFeet(unit)
	p.mover.Relocate([3]float64{u[0] - 4, u[1], u[2]})
	swap, pistol := false, false
	for end := a.now + 3; a.now < end && !(swap && pistol); {
		a.step()
		if expr.Float(view.Var(unit.ID, 0, 31)) != 2 {
			continue
		}
		if server, client := madeStateOn(view, unit, 0x15, 36); server && client {
			swap = true
		}
		if server, client := madeStateOn(view, unit, 0x1134, 48); server && client {
			pistol = true
		}
	}
	if !swap || !pistol {
		t.Fatalf("within 3 s at 4 m her client held #31 = %v, the swap's animation (0x15 n36) %v, the pistol's mapping (0x1134 n48) %v",
			view.Var(unit.ID, 0, 31), swap, pistol)
	}
}
