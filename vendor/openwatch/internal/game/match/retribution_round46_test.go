// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Round 46 (docs/RETRIBUTION.md).

// Catches (live 1880: "the extraction dropship still doesn't appear"; it stood at its placement 160.25 1.14 35.88, 73 m from the
// boarding marker 1712): its landing clip is played relative to the entity 0x146E's #14318 names, the marker at 211.5 7.5 -22,
// and the client draws the ship from its records. Once it lands, its records put it there.
func TestARetributionDropshipLandsAtItsClipsOrigin(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	var ship *mapobjs.Runner
	for _, r := range a.m.objects.Runners {
		if r.Placeable == 1802 {
			ship = r
		}
	}
	if ship == nil {
		t.Fatal("no dropship object (placeable 1802)")
	}
	a.runToPlay()
	a.live(2, p) // the player at the start, 200 m off: the records reach him there too
	ship.Comp.SendMessage(guidname.MessageDropshipFlyIn, &runtime.Params{ByID: map[int]expr.Value{}}, 0)
	var last [3]float64
	got := false
	for end := a.now + 18; a.now < end; { // past the 16.67 s landing (the flight: retribution_dropship_test.go)
		a.live(0.05, p)
		for _, u := range a.m.RemoteMovements(p) {
			if u.Entity == ship.Entity() && u.Movement != nil {
				last, got = u.Movement.Position, true
			}
		}
	}
	if !got || unitDist(last, archives.DropshipOrigin) > 0.1 {
		t.Fatalf("the client's last record of the landing ship: %v (sent %v), want %v", last, got, archives.DropshipOrigin)
	}
}
