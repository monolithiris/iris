// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
)

// watchedRetribution is a Retribution bench whose one player's client is modelled from its first update (viewOf before the
// spawn) and acknowledges what it is sent a round trip later, so the map objects' statescript deltas reach it.
func watchedRetribution(t *testing.T) (*bench, *Player, *clientview.Client) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapRialtoArchives, guidname.ModeRetribution, "Retribution", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Retribution")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	a.m = New(&deps, game, guidname.CardRetributionStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	view := viewOf(t, a, p)
	a.ackDelay(p, pingTrip, nil)
	a.spawn(p)
	return a, p, view
}

// objectEntity is the entity of the running map object of a placeable.
func objectEntity(t *testing.T, a *bench, placeable int) uint32 {
	t.Helper()
	for _, b := range a.m.bodies {
		if a.m.byID[b.Entity()].Placeable == placeable {
			return b.Entity()
		}
	}
	t.Fatalf("no map object of placeable %d runs", placeable)
	return 0
}

// clientGraph is what a client holds of an entity's first instance of a graph: whether each of the given nodes' states is on
// (by authored uid), and the instance's variables.
type clientGraph struct {
	on   map[int]bool
	vars map[int]expr.Value
}

func clientGraphOf(t *testing.T, a *bench, view *clientview.Client, entity uint32, graphIndex int, uids ...int) clientGraph {
	t.Helper()
	out := clientGraph{on: map[int]bool{}, vars: map[int]expr.Value{}}
	if !view.Exists(entity) {
		return out
	}
	e := view.Entity(entity)
	if e.Body == nil {
		return out
	}
	number := -1
	for n, g := range e.Body.Instances {
		if g == graphIndex && (number < 0 || n < number) {
			number = n
		}
	}
	if number < 0 {
		return out
	}
	g := a.m.deps.Graphs.Graph(graphIndex)
	for _, uid := range uids {
		for index, node := range g.States {
			if node != nil && node.UID == uid {
				out.on[uid] = e.Body.States[[2]int{number, index}]
			}
		}
	}
	for key, v := range e.Body.Vars {
		if key[0] == number {
			out.vars[key[1]] = v
		}
	}
	return out
}

// The breaching device's own nodes (graph 0x144E, by authored uid) that drive its model's blend tree.
const (
	deviceGraph       = 0x144E
	devicePlaceable   = 2580
	deviceLookUID     = 46 // n26 OverrideModelLook 0x80D0: the ghost look before it is placed
	deviceArmedUID    = 35 // n16 Stack: #983 true while placed
	deviceUnfoldUID   = 41 // n22 DataFlowMapping 0x615 = 1
	deviceProgressUID = 47 // n27 DataFlowMapping 0x14E = #154
	deviceSpinUID     = 40 // n21 DataFlowMapping 0x619 = 1, under the 4 s wait n13 of 0xA08
	deviceGoneUID     = 15 // n8 Invisible
)

// Catches (the owner, L17, corrected: the breaching device "spins there, as if it sets itself up"): the client not being sent
// what plays the placed device's own animation. DATA: the device (placeable 2580, definition 0x23F5) has one graph, 0x144E, and a
// model component naming the blend tree 0x65D (m_36F54327), whose parameters (m_paramIds) are the data flows 0x619, 0x615 and
// 0x14E and whose clips are 0x51E8, 0x51E9 (its time taken from the data flow 0x14E) and 0x51EA. Nothing but 0x144E's
// DataFlowMapping states sets those data flows: on 0xA06 (0x105C's state n71, which sends the charge #154 as the parameter 0x59F
// while it is on) n7 receives #154 and runs n16 (Stack, #983) -> n22 (0x615 = 1) -> n27 (0x14E = #154); on 0xA08 the 4 s wait
// n13 runs n21 (0x619 = 1), then n8 hides the device. The client runs those states remotely and draws the clips from them; it
// must have the states and the device's #154, which follows the charge 0x105C's ChaseVar n127 fills.
//
// Assisted: the player is held where he presses (the bench has no floor), and the charge is filled by the test at the end to
// bring the going off.
func TestThePlacedBreachingDevicesOwnAnimationReachesTheClient(t *testing.T) {
	a, p, view := watchedRetribution(t)
	a.runToPlay()
	device := objectEntity(t, a, devicePlaceable)
	front := [3]float64{-91, 3.15, -100.5}
	p.mover.Position = front
	a.live(1, p)
	uids := []int{deviceLookUID, deviceArmedUID, deviceUnfoldUID, deviceProgressUID, deviceSpinUID, deviceGoneUID}
	before := clientGraphOf(t, a, view, device, deviceGraph, uids...)
	if !before.on[deviceLookUID] || before.on[deviceUnfoldUID] || before.on[deviceProgressUID] {
		t.Fatalf("before the device is placed the client has its states %v: not the ghost look alone", before.on)
	}
	for i := 0; i < 3; i++ { // the interact places the device
		p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Buttons: 0x04, Subframe: commands.NoSubframe}})
		p.mover.Position = front
		a.run(0.016)
	}
	a.live(1, p)
	obj := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	if phase := expr.Int(obj.FindVar(expr.InstanceScope, archives.PhaseVar, false).Value()); phase != archives.PhaseArming {
		t.Fatalf("phase %d after the device was placed", phase)
	}
	a.live(9, p)
	placed := clientGraphOf(t, a, view, device, deviceGraph, uids...)
	for _, uid := range []int{deviceArmedUID, deviceUnfoldUID, deviceProgressUID} {
		if !placed.on[uid] {
			t.Errorf("10 s after the device was placed the client does not have its state of uid %d on: %v", uid, placed.on)
		}
	}
	if placed.on[deviceLookUID] || placed.on[deviceSpinUID] {
		t.Errorf("the placed device's client states %v: the ghost look or the going off's spin is on", placed.on)
	}
	charge := expr.Float(obj.FindVar(expr.InstanceScope, archives.ChargeVar, false).Value())
	shown := expr.Float(placed.vars[archives.ChargeVar])
	if charge <= 0 || shown <= 0 || charge-shown > 0.01 {
		t.Fatalf("the charge is %v and the client's device has #154 = %v: the clip 0x51E9 does not follow the charge", charge, shown)
	}
	obj.Write(expr.VarRef{Scope: expr.InstanceScope, ID: archives.ChargeVar}, true, 1.0)
	spun := false
	for waited := 0.0; ; waited += 0.016 {
		if waited > 12 { // the charge's 2 s, the wait's 4 s, then the device's own 4 s
			t.Fatalf("the device did not go off: the client has %v", clientGraphOf(t, a, view, device, deviceGraph, uids...).on)
		}
		p.mover.Position = front
		a.live(0.016, p)
		now := clientGraphOf(t, a, view, device, deviceGraph, uids...)
		spun = spun || now.on[deviceSpinUID]
		if now.on[deviceGoneUID] {
			if now.on[deviceSpinUID] {
				t.Error("the device is hidden with its spin still on")
			}
			break
		}
	}
	if !spun {
		t.Error("the device went off without the client being sent its spin (0x619)")
	}
}

// watchedStorm is watchedRetribution on Storm Rising: one player, his client modelled from its first update and acknowledging
// a round trip later; the players are healed every tick (keepAlive), as stormToCard has them.
func watchedStorm(t *testing.T) (*bench, *Player, *clientview.Client) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapHavanaStormRising, guidname.ModeStormRising, "Storm Rising", false, []int{4})
	if !ok {
		t.Fatal("the data cannot host Storm Rising")
	}
	a := &bench{t: t, now: 1000, tick: 1000, boxes: map[*Player]*testBox{}}
	deps := *testDeps(t)
	a.m = New(&deps, game, stormStoryNormal, func(p server.Player) { a.left = append(a.left, p.(*Player)) })
	p := a.join(1, "A", 0)
	view := viewOf(t, a, p)
	a.onTick = func() { a.keepAlive([]*Player{p}) }
	a.ackDelay(p, pingTrip, nil)
	a.spawn(p)
	return a, p, view
}

// stormThroughTheDistillery plays Storm Rising to its fourth card as stormToCard does, without taking the bench's onTick: the
// garage door, the street, the distillery and its survival. The units kick the arrival gates and doors on the way.
func stormThroughTheDistillery(a *bench, players []*Player) {
	a.t.Helper()
	a.stormToPlay(players)
	var door [3]float64
	a.stormWaitFor(40, "the go-to task on the door", func() bool {
		at, ok := a.stormTaskTarget(0x127A)
		door = at
		return ok
	})
	a.stormTeleport(players[0], [3]float64{door[0] - 1.5, door[1], door[2]})
	a.run(1)
	a.stormPress(players[0], interactButton)
	a.stormWaitFor(10, "the second card", func() bool { return a.stormCard() >= 1 })
	a.stormPast(players, stormRoute, 12, func() bool { return a.stormCard() >= 2 })
	a.stormPast(players, stormDistillery, 15, func() bool { return a.stormCard() >= 3 })
	a.stormPast(players, slices.Repeat(stormDistillery, 4), 15, func() bool { return a.stormCard() >= 4 })
}

// Catches (the census of set pieces, the thing's own motion): Storm Rising's arrival gates kicked open with no burst at the
// gate. DATA: each gate (definition 0x2F73, graph 0x1CB7) has the map set its #20430 to an entity reference, the effect
// placeable beside it (definition 0x2FF5: effect 0x2B04, graph 0x1C91). When a unit kicks the gate (0x7C8), n30
// PhysicsExplosion runs n56 (data flow 0x70C = 1) and the wait n57 (0.5 s), then n58 tells #20430 0xDCB, on which 0x1C91 n0
// sets the effect's data flow 0x70C = 1 (a networked state). The map objects' reader dropped every entity reference of a
// placeable's graph overrides, so #20430 named nothing and the burst never began.
func TestAStormRisingGateKickedOpenBurstsAtTheGate(t *testing.T) {
	a, p, view := watchedStorm(t)
	effects := map[uint32]bool{}
	gates := map[uint32]uint32{} // gate entity -> the effect its #20430 names
	for _, b := range a.m.bodies {
		switch a.m.byID[b.Entity()].Definition {
		case 0x0400000000002FF5:
			effects[b.Entity()] = true
		case 0x0400000000002F73:
			gates[b.Entity()] = 0
		}
	}
	if len(gates) != 5 || len(effects) != 5 {
		t.Fatalf("%d gates and %d gate effects run, want 5 and 5", len(gates), len(effects))
	}
	for g := range gates {
		v := a.m.objects.Runner(g).Instance(0x1CB7).FindVar(expr.InstanceScope, 20430, false)
		if v == nil || !effects[expr.ToEntity(v.Value())] {
			t.Fatalf("the gate %08X's #20430 is %v: not the effect placeable beside it", g, v)
		}
		gates[g] = expr.ToEntity(v.Value())
	}
	blasted := map[uint32]int{} // gate -> the tick its kick's blast began
	burst := map[uint32]bool{}  // effect -> its 0x1C91 n0 is on in the client
	prev := a.onTick
	a.onTick = func() {
		prev()
		for g, e := range gates {
			if s := a.m.objects.Runner(g).Instance(0x1CB7).State(13); s != nil && s.Active && blasted[g] == 0 {
				blasted[g] = a.tick
			}
			burst[e] = burst[e] || clientGraphOf(t, a, view, e, 0x1C91, 87).on[87]
		}
	}
	stormThroughTheDistillery(a, []*Player{p})
	if len(blasted) == 0 {
		t.Fatal("no gate was kicked open by the fourth card")
	}
	a.run(1) // the wait's 0.5 s and a round trip
	for g, at := range blasted {
		if !burst[gates[g]] {
			t.Errorf("the gate %08X was kicked open at tick %d and the client never had the burst of %08X on", g, at, gates[g])
		}
	}
}

// Catches (the census of set pieces, the ship's own motion): Retribution's extraction dropship flying its clips about no anchor.
// DATA: the dropship (definition 0x229B, graph 0x146E) has the map set #14318 to an entity reference; the clips n10 and n13
// (StateAnim, m_usage AnimatedMoverCtrl) and n10's m_scriptAnimatedMoverAnchor play the animated mover about #14318. The map
// objects' reader dropped the reference, so the server and the client had no anchor.
func TestRetributionsExtractionDropshipHasItsAnchor(t *testing.T) {
	a, p, view := watchedRetribution(t)
	a.runToPlay()
	a.live(1, p)
	var ship uint32
	for _, b := range a.m.bodies {
		if a.m.byID[b.Entity()].Definition == 0x040000000000229B {
			ship = b.Entity()
		}
	}
	if ship == 0 {
		t.Fatal("the extraction dropship does not run")
	}
	v := a.m.objects.Runner(ship).Instance(0x146E).FindVar(expr.InstanceScope, 14318, false)
	if v == nil || !expr.ValidEntity(expr.ToEntity(v.Value())) {
		t.Fatalf("the dropship's #14318 is %v: no anchor entity", v)
	}
	anchor := expr.ToEntity(v.Value())
	if _, placed := a.m.byID[anchor]; !placed && anchor&0x80000000 == 0 {
		t.Fatalf("the dropship's anchor %08X is no placeable of the map", anchor)
	}
	shown := clientGraphOf(t, a, view, ship, 0x146E).vars[14318]
	if expr.ToEntity(shown) != anchor {
		t.Fatalf("the client's dropship has #14318 = %v, the server %08X", shown, anchor)
	}
}
