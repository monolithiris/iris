// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

// The definitions of a Soldier: 76's Helix Rocket and Biotic Field canister (his graph's volleys, 0x257); the field is
// guidname.EntityField.
const (
	helixRocket   = 0x040000000000072C
	fieldCanister = 0x040000000000072D
)

// ackedDeathmatch is a two-player Deathmatch whose games acknowledge everything they are queued (so each body's statescript
// goes to the other game as it does live) and whose frame loop runs every tick (RemoteMovements).
func ackedDeathmatch(t *testing.T, tune func(*Deps)) (*bench, []*Player) {
	t.Helper()
	a, ps := deathmatchBench(t, 2, tune)
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
			box := a.boxes[p]
			for ; box.acked < len(box.entities); box.acked++ {
				if s, ok := box.entities[box.acked].Stream.(interface{ Arrived(int) }); ok {
					s.Arrived(box.entities[box.acked].ChunkLast)
				}
			}
		}
	}
	return a, ps
}

// soldierShots has ps[0] pick Soldier: 76 and fire a Helix Rocket, then a Biotic Field; it returns the tick before the first.
// A pick is taken only in a spawn room of the team or while dead (refusedOutsideRoom), and a free-for-all has no spawn room, so
// ps[0] dies first and Soldier comes with the respawn.
func soldierShots(t *testing.T, a *bench, ps []*Player) int {
	t.Helper()
	a.run(3)
	if !a.m.combat.Kill(ps[0], ps[1]) {
		t.Fatal("the kill did not kill")
	}
	soldier := heroNamed(t, "Soldier: 76")
	a.pick(ps[0], soldier)
	for i := 0; i < 40 && (ps[0].hero.GUID != soldier || a.m.combat.IsDead(ps[0])); i++ {
		a.run(0.5)
	}
	if ps[0].hero.GUID != soldier || a.m.combat.IsDead(ps[0]) {
		t.Fatalf("no living Soldier: 76 20 s after the pick while dead (%s, dead %v)", ps[0].hero.Name, a.m.combat.IsDead(ps[0]))
	}
	a.run(4)
	if ps[0].hero.GUID != guidname.HeroSoldier76 {
		t.Fatalf("the shooter plays %s, want Soldier: 76", ps[0].hero.Name)
	}
	start := a.m.tick
	a.hold(ps[0], btnSecondary, 0.032)
	a.run(2)
	a.hold(ps[0], btnAbility2, 0.032)
	a.run(4)
	return start
}

// TestTheOtherPlayerIsSentTheBioticFieldWhereItIsPlaced: the other player's client is sent the field where its canister landed
// with that place in a movement block. 03DC holds a movement component, which places the entity, and a create with the
// transform alone stood it at the map's origin (seen 2026-11-12: the field showed on its shooter's client and on no other).
func TestTheOtherPlayerIsSentTheBioticFieldWhereItIsPlaced(t *testing.T) {
	t.Parallel()
	a, ps := ackedDeathmatch(t, nil)
	start := soldierShots(t, a, ps)
	other := ps[1]
	data, err := a.m.cutReel(other, other.entity, start, a.m.tick, nil) // what the other player's client was sent
	if err != nil || len(data) == 0 {
		t.Fatalf("a cut of the other player's views: %v", err)
	}
	r, err := servertest.ReadReel(data)
	if err != nil {
		t.Fatal(err)
	}
	fields := 0
	for _, fr := range r.Frames {
		for _, e := range fr.Records {
			if e.Op != world.OpCreate || e.Create == nil || e.Create.Definition != guidname.EntityField {
				continue
			}
			fields++
			m := e.Create.Movement
			if m == nil {
				t.Fatalf("the field's create at tick %d has no movement block", fr.Tick)
			}
			if d := dist(m.Position, [3]float64{float64(e.Create.Position[0]), float64(e.Create.Position[1]), float64(e.Create.Position[2])}); d > 0.01 {
				t.Errorf("the field's movement block places it %.2f m from its transform", d)
			}
		}
	}
	if fields != 1 {
		t.Errorf("%d field creates, want 1", fields)
	}
}
