// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/world"
)

// Catches: component 51 field 50 (HealthState +0x440, the entity STUConfigVarGetKiller reads at the component's +0x4A0) not sent with a
// death, sent again with every later health update, or KilledBy answering a living body's credit, a body without vitals
// as known, or the dead test another way.
func TestKilledByIsHealthFieldFiftyOfADeadBody(t *testing.T) {
	t.Parallel()
	v := &Vitals{Entity: 0x202}
	v.Most[world.HealthPool], v.Now[world.HealthPool] = 200, 0
	v.hasID[world.HealthPool], v.ids[world.HealthPool] = true, 1
	v.KilledBy = 0x100
	values := v.Component([]int{world.HealthPool}).Values
	if len(values) != 51 || values[50] != uint32(0x100) || values[48] != nil || values[49] != nil {
		t.Fatalf("death update: %d values, field 50 %v", len(values), values[len(values)-1])
	}
	if again := v.Component([]int{world.HealthPool}).Values; len(again) != 3*world.PoolsPerKind {
		t.Fatalf("field 50 sent again (%d values)", len(again))
	}
	if err := world.WriteComponents(world.NewRecord(0), world.Components{world.Component{Index: 51, Values: values}}); err != nil {
		t.Fatalf("writing: %v", err)
	}
	c := &Combat{vitals: map[uint32]*Vitals{0x202: v}}
	if killer, dead, known := c.KilledBy(0x202); killer != 0x100 || !dead || !known {
		t.Fatalf("dead body: %08X dead=%v known=%v", killer, dead, known)
	}
	v.Now[world.HealthPool] = 1
	if _, dead, known := c.KilledBy(0x202); dead || !known {
		t.Fatalf("living body: dead=%v known=%v", dead, known)
	}
	if _, _, known := c.KilledBy(0x303); known {
		t.Fatal("a body without vitals is known")
	}
}

func TestHealthSnapshotCarriesTheKillerWithoutConsumingTheUpdate(t *testing.T) {
	t.Parallel()
	const killer = uint32(0x100)
	p := newTold(0, 0x202)
	v := NewVitals(p.Body(), 200, 0, 0)
	v.ZeroAll()
	v.KilledBy, v.HasDied = killer, true
	check := func(c world.Component, want uint32) {
		t.Helper()
		if len(c.Values) <= 50 || c.Values[50] != want {
			t.Fatalf("component 51 has %d fields, last %v, want field 50 equal to %#x", len(c.Values), c.Values[len(c.Values)-1], want)
		}
	}
	check(v.Whole(), killer)
	check(v.Component([]int{world.HealthPool}), killer)
	check(v.Whole(), killer)
	if got := v.Component([]int{world.HealthPool}); len(got.Values) != 3*world.PoolsPerKind {
		t.Fatalf("the snapshot armed another delta with %d fields", len(got.Values))
	}
	c := &Combat{vitals: map[uint32]*Vitals{p.Body(): v}}
	p.script.World = &driver.BodyWorld{} // the revive tells the script its pools
	if !c.Revive(p) {
		t.Fatal("could not revive the body")
	}
	v.Whole()
	check(v.Component([]int{world.HealthPool}), 0)
}
