// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// The hold zone's 0x14D4 n5-n14 destroys units and vehicles outside its area when the mode holds 0xA79.
func TestRetributionHoldZoneDestroysTheUnitsOutsideIt(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryLegendary)
	a.runToPlay()
	a.live(2, p)
	outside := [3]float64{150, -1.2, -20}
	inside := [3]float64{180, -1.2, -20}
	stranded := a.stormMake(guidname.HeroTrooper, outside, outside)
	kept := a.stormMake(guidname.HeroTrooper, inside, inside)
	if stranded == nil || kept == nil {
		t.Fatal("could not make the two units")
	}
	ship, made := a.m.madeSet().MakeEntity(nodes.Making{
		Definition: guidname.EntityGunship, Plain: true, Team: 1, HasTeam: true,
		Position: expr.Vec3{X: outside[0], Y: outside[1], Z: outside[2]},
	})
	if !made {
		t.Fatal("could not make the vehicle")
	}
	spawns := &a.m.waves.spawning
	flight := &vehicle{entity: ship, body: guidname.EntityGunship,
		way: []archives.Segment{{At: outside, B: [3]float64{-100, 0, 0}}}, speed: 30}
	spawns.flights = append(spawns.flights, flight)

	var zone *runtime.Component
	for _, r := range a.m.objects.Runners {
		if r.Comp.Running(0x14D4) != nil {
			zone = r.Comp
			break
		}
	}
	if zone == nil {
		t.Fatal("the hold zone is missing")
	}
	zone.HoldMessage(runtime.Delivery{
		From: runtime.SourceKey{Entity: GameModeEntity}, Sender: GameModeEntity,
		Message: 0x0240000000000A79, Held: true,
	})
	a.live(1.5, p)
	if !stranded.Gone() {
		t.Errorf("the unit outside the zone remains at %v", stranded.Position)
	}
	if kept.Gone() {
		t.Error("the unit inside the zone was removed")
	}
	if a.m.made.Get(ship) != nil || slices.Contains(spawns.flights, flight) {
		t.Error("the vehicle outside the zone was not removed")
	}
}
