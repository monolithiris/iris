// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// TestTheBioticFieldCanisterRicochetsOffWallsAndCeilingsAndOrientsItsField (s173): Soldier: 76's Biotic Field volley (0x257 n4,
// canister 0x72D) carries a ricochet block (m_projectileRicochet m_projectileRicochet, STUStatescriptWeaponProjectileRicochet): wall and
// ceiling ricochets allowed, floor null, m_restitution 0.1, m_numRicochetsWithoutDestroyingSelf 9; its landing spec
// (m_projectileSpawn) has m_spawnOnFloorContact and m_orientToHitNormal set. So the canister bounces off a wall with a tenth of
// its speed into it, ends on a floor (where the field opens), and the field stands on that floor's normal. The rocket flight
// reads the block generically (ReadFlight -> bounceOf, Bounce.response; 30 volleys carry one); s162's note that the canister
// ends at its first wall contact was wrong: a match bench cannot even reach the wall from the throw (49 m/s down, 9.8 ahead,
// made inside the shooter's own capsule radius), so the data and the response are what is tested.
func TestTheBioticFieldCanisterRicochetsOffWallsAndCeilingsAndOrientsItsField(t *testing.T) {
	t.Parallel()
	g := scripttest.Graphs(t).Graph(0x257)
	if g == nil {
		t.Fatal("no graph 257")
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	state := inst.NodeState(g.Node(4))
	f := ReadFlight(state)
	b := f.Bounce
	if b == nil {
		t.Fatal("no ricochet block read from 0x257 n4")
	}
	if b.World != [3]bool{true, true, false} || b.Entity || b.Max != 9 || math.Abs(b.Restitution-0.1) > 1e-6 {
		t.Fatalf("ricochet %+v: want ceiling+wall, not floor nor entities, 9 ricochets, restitution 0.1", *b)
	}
	if !landingOrients(state) || !landingContacts(state)[2] {
		t.Fatalf("landing spec: orient %v contacts %v, want m_orientToHitNormal and m_spawnOnFloorContact", landingOrients(state), landingContacts(state))
	}
	wall := rocketHit{normal: Vec{0, 0, -1}, category: f.Category(0)}
	floor := rocketHit{normal: Vec{0, 1, 0}, category: f.Category(1)}
	ceiling := rocketHit{normal: Vec{0, -1, 0}, category: f.Category(-1)}
	if !f.bouncesOn(wall) || !f.bouncesOn(ceiling) || f.bouncesOn(floor) {
		t.Fatalf("bounces on wall %v ceiling %v floor %v, want true true false", f.bouncesOn(wall), f.bouncesOn(ceiling), f.bouncesOn(floor))
	}
	got := b.response(Vec{0, -49, 9.8}, wall.normal)
	if math.Abs(got[0]) > 1e-9 || math.Abs(got[1]+49) > 1e-6 || math.Abs(got[2]+0.98) > 1e-6 {
		t.Fatalf("off the wall the canister leaves at %v, want (0, -49, -0.98): the along-the-wall part kept, a tenth of the part into it back out", got)
	}
}
