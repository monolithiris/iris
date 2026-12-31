// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches (the owner, L17: the breach's blast "throws the players back"): the server-only blast of Retribution's breach not
// pushing anyone. DATA: when "Survive Until the Breach" ends, 0x105C n128 ends into the charge n127 (2 s) and the wait n145, which
// tells the device 0xA08 (its own 4 s wait 0x144E n13, the explosion effect 0x22AF, then 0x15D1 on the entity tagged 0x566) and
// after its 4 s sets the radius #422 to 20 (n193) and #9936 to the point tagged 0x560 (n194, placeable 2225, in front of the
// door, turned to face the players), then searches a 70 degree cone 20 m round that point (n191, every player) into the package
// n189: amount 0, push 20, vertical floor 6, one ring of 20 m, centred on the point. Before, the search looked along +z (the
// point's turn was not read) and found nobody, and the mode entity's world gave no package's push. A player beyond the point,
// behind the cone, is not pushed.
//
// Assisted: the test holds the players at their places (the bench has no floor) and fills the breach's charge itself (the
// waves are off).
func TestTheBreachBlastThrowsThePlayersInItsConeBack(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(2, p, q)
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	front := [3]float64{-91, 3.15, -100.5}  // by the device, 2.8 m before the blast's point
	behind := [3]float64{-86, 3.15, -100.5} // past the point, outside its cone
	p.mover.Position, q.mover.Position = front, behind
	a.live(2, p, q)
	for i := 0; i < 3; i++ { // the interact places the device
		p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = front
		a.run(0.016)
	}
	a.live(2, p, q)
	if phase := expr.Int(obj.FindVar(expr.InstanceScope, archives.PhaseVar, false).Value()); phase != archives.PhaseArming {
		t.Fatalf("phase %d after the device was placed", phase)
	}
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: archives.ChargeVar}, true, 1.0)
	hold := func() {
		for _, pl := range []*Player{p, q} {
			pl.TakeCommands([]commands.Command{{Frame: commandsOf(pl) + 1, Subframe: commands.NoSubframe}})
		}
		p.mover.Position, q.mover.Position = front, behind
		p.mover.Velocity, q.mover.Velocity = [3]float64{}, [3]float64{}
	}
	for waited := 0.0; !p.mover.KnockPending(); waited += 0.016 {
		if waited > 10 { // the charge's 2 s and the wait's 4 s
			t.Fatal("the breach went off and pushed nobody")
		}
		hold()
		a.run(0.016)
	}
	if q.mover.KnockPending() {
		t.Error("the blast pushed a player behind its point, outside its cone")
	}
	p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Subframe: commands.NoSubframe}})
	a.run(0.016) // the push lands at the next command's tick
	if v := p.mover.Velocity; v[0] > -15 || v[1] < 4 {
		t.Fatalf("the push on the player before the door is %v: not back (-x) by about 20 and up by about 6", v)
	}
}

// Catches (the census of set pieces, the owner's L17): Storm Rising's truck going off at the win without throwing anyone back.
// DATA, 0x1A52 on the truck (placeable 325): its state 39 plays the blast's anim and the effect 0x2A15 at the point tagged 0x3AC
// and, server-only, sets #422 to 15 and #9936 to that point, searches 15 m round it for everyone but the truck (n99 rejects the
// tag 0x70D) and gives each the package n101: amount 0, push 20, vertical floor 15, one ring of 15 m. The package is the map
// object's, so nobody is credited with it, and an uncredited package pushed nobody.
//
// Assisted: the test teleports the player to the truck to arm it, as TestStormRisingsArmedTruckWinsTheMission does, then holds
// him 8 m from the blast's point (the bench has no floor).
func TestTheStormRisingTrucksBlastThrowsThePlayerBack(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, false)
	p := players[0]
	a.stormToCard(players, 6)
	truck := a.stormTruck()
	a.stormWaitFor(30, "the arming task 0x1971", func() bool { return a.m.mode.Comp.Running(0x1971) != nil })
	at, _, _ := truck.Pose()
	a.stormTeleport(p, [3]float64{at[0] - 1.5, at[1], at[2]})
	a.run(1)
	a.stormPress(p, interactButton)
	points := a.m.modePlay.mode.Tagged(0x0D600000000003AC)
	if len(points) != 1 {
		t.Fatalf("the points tagged 0x3AC: %v", points)
	}
	centre, _ := a.m.mode.Point(points[0])
	near := [3]float64{centre.X - 8, centre.Y, centre.Z} // 8 m from the blast's point, on the truck's side
	for waited := 0.0; !p.mover.KnockPending(); waited += 0.016 {
		if waited > 30 {
			t.Fatalf("the truck went off (over %v) and pushed nobody", a.m.over())
		}
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe}})
		p.mover.Position, p.mover.Velocity = near, [3]float64{}
		a.step()
	}
	p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe}})
	a.step() // the push lands at the next command's tick
	if v := p.mover.Velocity; v[0] > -15 || v[1] < 10 {
		t.Fatalf("the push on the player 8 m from the blast is %v: not out (-x) by about 20 and up by about 15", v)
	}
}

// Catches (the census of set pieces, item 3 of the second part): a map object's PhysicsExplosion going nowhere. DATA: Storm
// Rising's arrival gates (definition 0x2F73, graph 0x1CB7, breakable props of the map) are kicked open by n30, a
// PhysicsExplosion of magnitude 100 over 3 m, damage class 10, at the gate: the gate's own zone breaks by it. The map objects'
// world had no physics for the blast (no nodes.Exploder), so a kicked gate stood whole, a wall where the clients' gate swung.
func TestAStormRisingGateKickedOpenBreaksByItsBlast(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, true) // the map's collision: the props' shapes
	a.onTick = func() { a.keepAlive(players) }
	gates := map[uint32]int{} // gate entity -> placeable
	for _, b := range a.m.bodies {
		if o := a.m.byID[b.Entity()]; o.Definition == 0x0400000000002F73 {
			gates[b.Entity()] = o.Placeable
		}
	}
	kicked := map[int]bool{}
	prev := a.onTick
	a.onTick = func() {
		prev()
		for g, placeable := range gates {
			if s := a.m.objects.Runner(g).Instance(0x1CB7).State(13); s != nil && s.Active {
				kicked[placeable] = true
			}
		}
	}
	stormThroughTheDistillery(a, players)
	if len(kicked) == 0 {
		t.Fatal("no gate was kicked open by the fourth card")
	}
	for placeable := range kicked {
		props := 0
		for i := range a.m.solids {
			if s := &a.m.solids[i]; s.prop && s.object.Placeable == placeable {
				props++
				if !s.broken {
					t.Errorf("the gate of placeable %d was kicked open and its prop stands whole", placeable)
				}
			}
		}
		if props == 0 {
			t.Errorf("the gate of placeable %d is no breakable prop of the map", placeable)
		}
	}
}
