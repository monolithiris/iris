// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

func TestLateViewerGetsCurrentHealthPoolsInTheBodyCreate(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Zarya", guidname.HeroZarya, 0})
	a, owner := s.a, s.order[0]
	outOfSpawnRoom(owner)
	a.run(0.1)
	v := a.m.combat.VitalsOf(owner)
	if v.Most != [3]float64{200, 0, 200} {
		t.Fatalf("Zarya's authored base pools are %v, want 200 health and 200 shields", v.Most)
	}
	v.Damage(55)
	if !v.AddPart("overhealth", world.ArmourPool, 0, 27, true) {
		t.Fatal("could not add the temporary pool")
	}
	a.run(0.1)
	if changed := v.Changed(); len(changed) != 0 {
		t.Fatalf("health update still pending before observer joins: %v", changed)
	}
	viewer := a.join(2, "Late viewer", 1)
	var create *world.EntityUpdate
	for _, u := range a.m.spawnUpdates(viewer) {
		if u.Entity == owner.Body() && u.Op == world.OpCreate {
			create = u
			break
		}
	}
	if create == nil {
		t.Fatal("late viewer did not get Zarya's body")
	}
	got, err := create.Build(0)
	if err != nil {
		t.Fatal(err)
	}
	health := world.Health(200, 200, 0, 200)
	health.Values[world.ShieldsPool*world.PoolsPerKind] = world.Pool(1, world.ShieldsPool, 200, 145)
	health.Values[world.ArmourPool*world.PoolsPerKind+1] = world.PartPool(4, world.ArmourPool, 27, 27, world.PoolFlags{Transient: true, Intrinsic: true})
	components := world.Components{{Index: 26, Values: []any{owner.teamBits() | owner.kindBits()}}, health,
		{Index: 123, Values: []any{owner.heroGUID()}}}
	want, err := a.m.placedCreateAs(0, bodyFlags, owner.ownBodyGUID(), a.m.restPose(owner), owner.skinOf(), components)
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, _ := got.Bytes()
	wantBytes, _ := want.Bytes()
	if got.Len() != want.Len() || !bytes.Equal(gotBytes, wantBytes) {
		t.Fatalf("body create has %d bits, want the %d-bit create with 145 shields and 27 temporary armour", got.Len(), want.Len())
	}
}
