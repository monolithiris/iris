// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server"
)

// rotundaDoor is the placeable of the door (definition 0x2446, graph 0xD32) on the west side of the extraction zone 1406
// 163.3 -1.2 -21.0: the door between the rotunda and the way the players come.
const rotundaDoor = 2726

// Catches (s169, the user: "players can get stuck before the final phase in the 'spawn room' if someone triggers the end battle
// scene and others are still behind as the doors close"), over the map's own collision and its doors, which the s95 bench
// (TestS95HoldPullsPlayersLeftBehindIntoTheZone) has none of. DATA: 0x105C n55 (#13601 > 1 and !#13602) -> n68: in the hold
// and after (#13601 > 2) n69 holds 0x702 with 0x3C5 false on the map's doors, so 0xD32 n23 shuts them (door 2726 plays its
// shut clip); in the rendezvous n10 holds it with 0x3C5 true on the 0x30E doors. The hold (n166) holds 0xA79 on the zone
// 0x14D4, whose n1 tracks every player outside its volume and n2 moves them (#375) to it every second (n16). So a player left
// behind is in the zone before the door has shut (here 0.1 s after the hold begins, the door 2.5 s after). The bench has no
// units, so its hold ends within a second (phase 4, where n69 keeps the doors shut and 0xA79 is no longer held, as in the data).
func TestS169PlayerLeftBehindIsInTheZoneBeforeTheRotundaDoorShuts(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	lib := gameModels(t)
	game, _ := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	mode := game.ModeGUID
	lib.WorldWhenReady(game.MapGUID, game.Name, &mode)
	lib.Wait()
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	deps.Collision = lib
	a.m = New(&deps, game, guidname.CardRetributionStoryNormal, func(pl server.Player) { a.left = append(a.left, pl.(*Player)) })
	p := a.join(1, "A", 0)
	a.spawn(p)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	if a.m.baseWorld() == nil {
		t.Skip("the map's collision did not load")
	}
	var door *solid
	for i := range a.m.solids {
		if s := &a.m.solids[i]; s.object.Placeable == rotundaDoor && s.runner != nil {
			door = s
		}
	}
	if door == nil {
		t.Fatalf("no running solid for the rotunda door %d", rotundaDoor)
	}
	layer := func() uint64 { alias, _, _, _, _ := nodes.PlayingLayer(door.runner.Comp); return alias }
	a.live(2, p, q)
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	phase := func() int { return expr.Int(obj.FindVar(expr.InstanceScope, archives.PhaseVar, false).Value()) }
	p.mover.Position = [3]float64{-91, 3.15, -100.5} // by the breach prompt
	a.live(2, p, q)
	for i := 0; i < 3; i++ {
		frame := commandsOf(p) + 1
		at := p.mover.Position
		p.TakeCommands([]commands.Command{{Frame: frame, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = at
		a.run(0.016)
	}
	a.live(2, p, q)
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: archives.ChargeVar}, true, 1.0)
	a.live(3, p, q)
	if phase() != archives.PhaseRendezvous {
		t.Fatalf("phase %d, not the rendezvous", phase())
	}
	open := layer()
	behind := [3]float64{150, -1.2, -20.6} // west of the door, the way the players come
	q.mover.Position = behind
	a.live(1, p, q)
	p.mover.Position = archives.Rendezvous
	// Start the hold after setting up a player outside the zone and an open door.
	a.jumpToPhase(archives.PhaseHold)
	inBefore, shut := false, false
	for i := 0; i < 60 && !shut; i++ {
		inZone := across(q.mover.Position, archives.Rendezvous) <= 1
		a.live(0.1, p, q)
		if layer() != open {
			shut, inBefore = true, inZone
		}
	}
	if !shut {
		t.Fatalf("the rotunda door did not shut in the hold (layer %X)", layer())
	}
	if !inBefore {
		t.Fatalf("the player left behind was at %v, not in the zone, when the door shut", q.mover.Position)
	}
	if d := across(q.mover.Position, archives.Rendezvous); d > 1 {
		t.Fatalf("the player left behind is at %v, %.1f m from the zone, after the door shut", q.mover.Position, d)
	}
}
