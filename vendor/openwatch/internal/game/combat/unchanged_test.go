// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"io"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/logx"
)

// volleyHit is the hit definition (m_projectileImpact or m_projectileExplosion) of the volley of a graph with an authored unique id.
func volleyHit(t *testing.T, id, uid int, field string) *HitDef {
	t.Helper()
	store := scripttest.Graphs(t)
	g := store.Graph(id)
	if g == nil {
		t.Fatalf("no graph %04X", id)
	}
	comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x101, World: &runtime.BaseWorld{},
		Registry: nodes.New(), Graphs: store})
	inst, err := comp.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range g.Nodes {
		if n.UID == uid {
			h := NewHitDef(inst.State(n.State), n.Fields[field])
			if h == nil {
				t.Fatalf("%04X uid %d has no %s", id, uid, field)
			}
			return h
		}
	}
	t.Fatalf("graph %04X has no node of uid %d", id, uid)
	return nil
}

// Catches: an impact that names m_doNotApplyHealthValueChangeToEnemies dealing its amount to the enemy it reaches. The
// Dynamite's impact (0x14FD uid 103: 75, enemies flag set) flies through an enemy and takes nothing from it, whoever deals
// its burst; a control, the explosion of 0x2535 uid 4, writes both flags false. The flags are the spawn record's impact
// +0x80 / +0x81 and explosion +0x70 / +0x71.
func TestAnImpactThatLeavesEnemiesUnchangedTakesNothingFromThem(t *testing.T) {
	t.Parallel()
	dynamite := volleyHit(t, 0x14FD, 103, "m_projectileImpact")
	if !dynamite.Unchanged.Enemies || dynamite.Unchanged.Allies || dynamite.Amount <= 0 {
		t.Fatalf("0x14FD uid 103: unchanged %+v, amount %v; want enemies only and an amount", dynamite.Unchanged, dynamite.Amount)
	}
	if control := volleyHit(t, 0x2535, 4, "m_projectileExplosion"); control.Unchanged != (Unchanged{}) {
		t.Errorf("0x2535 uid 4: unchanged %+v, want neither (written false)", control.Unchanged)
	}
	made := Target{Entity: 9, Team: 1, Pet: true, PetScript: func() *driver.BodyScript { return nil }}
	shooter := newTold(0, 0x101)
	arena := poolsArena{madeArena: madeArena{made: made}, pools: [3]float64{200, 0, 0}, shooter: shooter}
	c := &Combat{cfg: Config{Arena: arena, NoMods: true, Log: logx.New(io.Discard)}, vitals: map[uint32]*Vitals{}, history: map[uint32][]historyEntry{}}
	r := &Rocket{Shooter: shooter, Direct: dynamite, Direction: Vec{0, 0, 1}}
	c.rocketDamage(r, rocketHit{body: true, enemy: made, found: true}, Vec{}, false)
	if v := c.vitalsOf(made); v.Total() != 200 {
		t.Errorf("the enemy the Dynamite flew through has %v of 200 left, want it whole", v.Total())
	}
}
