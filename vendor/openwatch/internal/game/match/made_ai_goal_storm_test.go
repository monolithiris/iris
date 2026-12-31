// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/expr"
)

// Catches (the owner's play of Storm Rising, live L4, the second card "Secure the Distillery"): the six units 0x1B31 n60 makes
// on the distillery's roof (the marker placeable 460 at 65.1, 10, -101) standing there for the rest of the card. Their
// controller script 0x19BD walks each to the drop point 0xC69 hands in (#13669, one of the six map points tagged 0x701: two by
// the skylight at 12.1 m, four on the floor at 6 m) within 10 m (n8, rejecting outside). The made host placed no map point, so
// the envelope was dropped and the script ended at once; then its samples lay at the roof's height and found no floor round a
// point 4 m below, though the Trooper's JumpDown (0x11E3 n31, 10 m) takes the way down. Assisted: the bench keeps the player
// alive and kills the street's units on the way (stormToCard); the squad itself is left alone.
func TestStormRisingsRoofSquadWalksToItsDropPoints(t *testing.T) {
	a, players := stormBench(t, stormStoryNormal, 1, true)
	a.stormToCard(players, 2)
	before := map[uint32]bool{}
	for _, e := range roofSquadPawns(a) {
		before[e.ID] = true
	}
	a.stormTeleport(players[0], [3]float64{57, 6, -83}) // the distillery's gate: within 60 m of its end tagged 0x702 (n66)
	var squad []uint32
	for range 3 * 62 { // the squad as it is made: on the marker
		a.step()
		for _, e := range roofSquadPawns(a) {
			if !before[e.ID] {
				before[e.ID] = true
				if squadDistance(e.Position, roofMarker) < 3 {
					squad = append(squad, e.ID)
				}
			}
		}
	}
	if len(squad) != 6 {
		t.Fatalf("%d units made on the roof marker, want the request's 6", len(squad))
	}
	a.run(10)
	down := 0
	for _, id := range squad {
		e := a.m.made.Get(id)
		if e == nil || e.Died() {
			continue
		}
		if squadDistance(e.Position, roofMarker) < 3 {
			t.Errorf("unit %X still on the roof marker at (%.1f %.1f %.1f)", id, e.Position.X, e.Position.Y, e.Position.Z)
		}
		if e.Position.Y < 7 {
			down++
		}
	}
	if down < 3 {
		t.Errorf("%d of the squad came down to the floor in 10 s, want the four sent to its points there", down)
	}
}

// roofMarker is the roof marker placeable 460 the squad is made on.
var roofMarker = [3]float64{65.1, 10, -101}

// roofSquadPawns are the made entities a made controller plays.
func roofSquadPawns(a *bench) []*entities.Entity {
	var out []*entities.Entity
	for e := range a.m.made.Each() {
		if _, ok := a.m.made.ControllerOf(e.ID); ok && !e.Gone() {
			out = append(out, e)
		}
	}
	return out
}

func squadDistance(at expr.Vec3, to [3]float64) float64 {
	return math.Sqrt((at.X-to[0])*(at.X-to[0]) + (at.Y-to[1])*(at.Y-to[1]) + (at.Z-to[2])*(at.Z-to[2]))
}
