// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
)

// Catches: a vehicle's spawn location brought nothing the server moved (the gunship and the boat were the hand director's, flown by
// hand along the encounter file's ways and their units made by hand at their seats): STUStatescriptStateDropshipMover is a plain
// state in the client, so its entity stood where it was made; a CreateEntity's m_aiHeroBundle was not read, so the gunship's
// 0x11E0 made no rider; a spawn location's entity references by UUID (0x1412's ways 0x35D1, 0x35D2) evaluated to nothing; and an
// Attach at a hard point (the riders' 0x1217 n7, the boat's 0x13AA) held no made body, which fell.
//
// DATA: spawn location 1670 (definition 0x20F4: performance 0x320F, one actor of roster 0x30E7, the gunship's bundle 0x06B...17)
// runs 0x1412 with its way in from waypoint 726 to 728 and out from 1846, speed 40 and riders #14041; the gunship's 0x11E0 makes
// them at its four hard points (n33..n37) 0.2 s after it is made (n19 -> n92), each running 0x1217, which holds it at the hard
// point until #13043 is 0x32F7 (the way in's end, n7); 1.5 s later (n43) the gunship takes its way out and at its end destroys
// itself (n88 -> n90, n11). Location 1111 (0x2493: performance 0x3759, roster 0x3758, the boat's 0x06B...18) runs 0x13A8: the boat
// makes its three riders (#14128) at its hard point 0x251, each held by 0x13AA, then runs its way from waypoint 1124 to 1127.
//
// ASSISTED: the player is invulnerable and the test brings each location's actor itself, as AISpawnSmartObjectLocs does
// (bringAtLocation); it proves no ordinary play.
func TestAVehicleSpawnLocationBringsItsVehicleAndRidersByTheirGraphs(t *testing.T) {
	cases := []struct {
		location, end, riders int
		body                  uint64
		leaves                bool
		output                string // an output the vehicle's path state binds, seen true or not 0 on the way
	}{
		{location: 1670, end: 728, riders: 4, body: guidname.EntityGunship, leaves: true, output: "m_out_OnApproachOrDropoff"},
		{location: 1111, end: 1127, riders: 3, body: guidname.EntityBoat, output: "m_out_Acceleration"},
	}
	for _, c := range cases {
		a, p := retributionOnTheMap(t, guidname.CardRetributionStoryNormal)
		setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
		a.runToPlay()
		a.live(2, p)
		w := a.m.waves
		var loc graph.AIPlaceable
		var end [3]float64
		for _, pl := range a.m.deps.Graphs.AIPlaceables(a.m.maps.MapGUID) {
			switch pl.Index {
			case c.location:
				loc = pl
			case c.end:
				end = pl.Position
			}
		}
		actors := a.m.locationActors(w.spawning.ecology(a.m.deps.Graphs), loc)
		if len(actors) != 1 {
			t.Fatalf("location %d brings %d actors, want its vehicle", c.location, len(actors))
		}
		id, ok := a.m.bringAtLocation(w, 1, actors[0])
		vehicle := a.m.made.Get(id)
		if !ok || vehicle.Definition != c.body {
			t.Fatalf("location %d made %v (%v), want the vehicle %X", c.location, vehicle, ok, c.body)
		}
		if c.body == guidname.EntityBoat {
			// The deck supports a rider released from stern hard point 0x264, above water at the approach's end.
			// The boat definition has a moving platform component and no character mover.
			at, known := (searchWorld{a.m}).HardPoint(id, 0x0DC0000000000264)
			start, down := [3]float64{at[0], at[1] + 1, at[2]}, [3]float64{0, -1, 0}
			_, tri, hit := a.m.madeGroundRay(start, down, 3, collision.Team1)
			if !known || !hit || tri.Owner != id {
				t.Errorf("boat's stern seat %v (%v): ground probe hit %08X (%v), want the boat %08X (character body %v)", at, known, tri.Owner, hit, id, vehicle.Body)
			}
		}
		riders := map[uint32]*entities.Entity{}
		reached, approached, heldFar, gone := false, false, 0.0, false
		for waited := 0.0; waited < 40 && !gone; waited += 0.1 {
			a.live(0.1, p)
			if vehicle.Gone() {
				gone = true
				break
			}
			at := [3]float64{vehicle.Position.X, vehicle.Position.Y, vehicle.Position.Z}
			reached = reached || across(at, end) < 1.5
			for e := range a.m.made.Each() {
				if e.Maker == id && e.Body {
					riders[e.ID] = e
				}
			}
			for _, st := range vehicle.Component().StatesOf(vehiclePathNode) {
				if out, ok := expr.Lvalue(st.Field(c.output)); ok && st.Active {
					if v := st.Inst.FindVar(out.Scope, out.ID, false); v != nil && expr.Truthy(v.Value()) {
						approached = true
					}
				}
			}
			if !reached {
				for _, r := range riders {
					if len(nodes.ActiveAttachments(r.Component())) > 0 {
						heldFar = max(heldFar, across([3]float64{r.Position.X, r.Position.Y, r.Position.Z}, at))
					}
				}
			}
		}
		if !reached {
			t.Errorf("location %d: the vehicle never came within 1.5 m of its way's end, waypoint %d %v", c.location, c.end, end)
		}
		if !approached {
			t.Errorf("location %d: its path state's %s was never written", c.location, c.output)
		}
		if len(riders) != c.riders {
			t.Errorf("location %d: the vehicle's graphs made %d riders, want %d", c.location, len(riders), c.riders)
		}
		if heldFar == 0 || heldFar > 4 {
			t.Errorf("location %d: the riders were held up to %.1f m off the vehicle on its way (0: never held)", c.location, heldFar)
		}
		for _, r := range riders {
			if len(nodes.ActiveAttachments(r.Component())) > 0 && !r.Died() {
				t.Errorf("location %d: rider %08X is still held on the vehicle at its way's end", c.location, r.ID)
			}
			if c.body == guidname.EntityBoat && r.Died() {
				t.Errorf("location %d: rider %08X died after release (last place %v)", c.location, r.ID, r.Position)
			}
		}
		if c.leaves != gone {
			t.Errorf("location %d: the vehicle gone %v, want %v (the gunship destroys itself at its way out's end)", c.location, gone, c.leaves)
		}
	}
}

// Catches: the seven directors whose smart objects can bring a vehicle (their spawn locations run 0x1412 or 0x13A8) left to the
// hand director, which flew its own gunships and boats.
//
// DATA (the map's placeables): 461, 834, 1105, 1422, 1606, 1668 and 2195 each have a fight whose STUAIFightConstraint_SmartObjects
// or _BonusSmartObjects asks a tag one of whose smart objects names a spawn location of definition 0x20F4 (the gunship's
// performance 0x320F) or 0x2493 (the boat's 0x3759): 1422's "Intro - Story Mode" tag 0x4CB (locations 1111 and 1670).
func TestTheVehicleDirectorsRunByTheirGraphs(t *testing.T) {
	a, p := retributionOnTheMap(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	a.live(2, p)
	for _, index := range []int{461, 834, 1105, 1422, 1606, 1668, 2195} {
		graphDirector(t, a, index)
	}
}

// A rider's landing graph (0x144D) reads the surface while it is on the deck.
func TestRetributionGunshipRiderLeavesTheDeckAfterRelease(t *testing.T) {
	a, p := retributionOnTheMap(t, guidname.CardRetributionStoryNormal)
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	a.runToPlay()
	a.live(2, p)
	w := a.m.waves
	var location graph.AIPlaceable
	for _, pl := range a.m.deps.Graphs.AIPlaceables(a.m.maps.MapGUID) {
		if pl.Index == 45 {
			location = pl
			break
		}
	}
	actors := a.m.locationActors(w.spawning.ecology(a.m.deps.Graphs), location)
	if len(actors) != 1 {
		t.Fatalf("location %d brings %d actors, want one gunship", location.Index, len(actors))
	}
	id, ok := a.m.bringAtLocation(w, 1, actors[0])
	if !ok {
		t.Fatal("the location did not bring its gunship")
	}
	onDeck := make(map[uint32]bool)
	for elapsed := 0.0; elapsed < 18; elapsed += 0.016 {
		a.live(.016, p)
		ship := a.m.made.Get(id)
		for e := range a.m.made.Each() {
			if e.Maker != id || !e.Body || e.Mover() == nil || len(nodes.ActiveAttachments(e.Component())) != 0 {
				continue
			}
			if e.Mover().Parent() == id {
				onDeck[e.ID] = true
			} else if onDeck[e.ID] && ship != nil && ship.Position.Y-e.Position.Y > 3 {
				return
			}
		}
	}
	t.Fatal("none of the released riders stood on the gunship's deck and dropped off it")
}

// Catches, live (the terrace's double gunship): gunships that flew at the same time shared one mover, so the first took the steps of all
// (104 m in 1.8 s) and the others stayed where they were made. DATA: locations 45 and 1670 fly at their #1002, 30 and 40 m/s.
func TestTwoGunshipsAtOnceEachFlyTheirOwnWay(t *testing.T) {
	a, p := retributionOnTheMap(t, guidname.CardRetributionStoryNormal)
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	a.runToPlay()
	a.live(2, p)
	w := a.m.waves
	speeds := map[int]float64{45: 30, 1670: 40}
	ships, last, flown := map[int]uint32{}, map[int]expr.Vec3{}, map[int]float64{}
	for _, pl := range a.m.deps.Graphs.AIPlaceables(a.m.maps.MapGUID) {
		if speeds[pl.Index] == 0 {
			continue
		}
		actors := a.m.locationActors(w.spawning.ecology(a.m.deps.Graphs), pl)
		if len(actors) != 1 {
			t.Fatalf("location %d brings %d actors, want one gunship", pl.Index, len(actors))
		}
		id, ok := a.m.bringAtLocation(w, 1, actors[0])
		if !ok {
			t.Fatalf("location %d did not bring its gunship", pl.Index)
		}
		ships[pl.Index] = id
	}
	const step = 0.016
	for elapsed := 0.0; elapsed < 3; elapsed += step {
		a.live(step, p)
		for index, id := range ships {
			ship := a.m.made.Get(id)
			if ship == nil {
				t.Fatalf("gunship %d is gone after %.1f s", index, elapsed)
			}
			at := ship.Position
			if before, seen := last[index]; seen && elapsed > 0.5 {
				far := across([3]float64{at.X, at.Y, at.Z}, [3]float64{before.X, before.Y, before.Z})
				flown[index] += far
				if far > speeds[index]*step*1.05 {
					t.Fatalf("gunship %d flew %.2f m in a tick, %.0f m/s, want at most %.0f", index, far, far/step, speeds[index])
				}
			}
			last[index] = at
		}
	}
	for index := range ships {
		if flown[index] < 40 {
			t.Errorf("gunship %d flew %.1f m in 2.5 s, want its way in", index, flown[index])
		}
	}
}
