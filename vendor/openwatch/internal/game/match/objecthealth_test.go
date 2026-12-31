// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"bytes"
	"slices"
	"testing"

	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/world"
)

func TestHostedObjectHealthIsSharedAndPublishedToItsViewers(t *testing.T) {
	store, err := graph.Parse([]byte(`{"bodies":{},"entities":{"0x0400000000000123":{"components":["STUHealthComponent"]}},"graphs":[
	{"index":1,"states":[0],"entries":[1],"nodes":[
	{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStateHealthPool","fields":{
	"m_isState":1,"m_healthType":0,"m_amount":{"$":"STUConfigVarFloat","m_value":100}}},
	{"pos":1,"rid":1,"state":null,"remote":-1,"class":"STUStatescriptEntry","fields":{
	"m_outPlug":{"$":"STUStatescriptOutputPlug","links":[[0,"m_beginPlug"]]}}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	m := &Match{deps: &Deps{}}
	boxes := []*testBox{{t: t}, {t: t}, {t: t}}
	for i, box := range boxes {
		p := &Player{m: m, slot: i, out: box, spawned: true}
		if i < 2 {
			p.seen.add(0x80000007, true)
		}
		m.players = append(m.players, p)
	}
	r, err := mapobjs.Start(mapobjs.Object{Placeable: 7, Definition: 0x0400000000000123, Graphs: []mapobjs.Graph{{Index: 1}}},
		mapobjs.Config{Graphs: store, Names: scripttest.Names(), Host: objectHost{m}})
	if err != nil {
		t.Fatal(err)
	}
	m.objects = mapobjs.NewSet(r)
	r.Step(0)
	if !m.scriptHealth(r.Entity(), -25) {
		t.Fatal("script damage missed the hosted object")
	}
	pools, known := objectHost{m}.Pools(r.Entity())
	if !known || pools.Now[0] != 75 || pools.Most[0] != 100 {
		t.Fatalf("shared object pools %+v, known %v", pools, known)
	}
	if value := m.objects.EntityVar(r.Entity(), 253); value != expr.F32(75) {
		t.Fatalf("object health member %v, want 75", value)
	}
	for i, box := range boxes {
		if i == 2 {
			if len(box.entities) != 0 {
				t.Fatal("health update preceded this viewer's object create")
			}
			continue
		}
		if len(box.entities) != 2 {
			t.Fatalf("viewer %d has %d health updates, want initial pool and damage", i, len(box.entities))
		}
		for _, update := range box.entities {
			record, err := update.Build(0)
			if err != nil || update.Entity != r.Entity() || update.Op != world.OpUpdate || !slices.Contains(record.Declared, 51) {
				t.Fatalf("viewer %d has no component-51 health update: %+v, %v", i, update, err)
			}
		}
	}
	// A late create carries the current health, even though that viewer missed
	// earlier updates. Disconnected viewers receive no further updates.
	component, _ := r.HealthComponent()
	part, _ := component.Values[world.HealthPool*world.PoolsPerKind].([]byte)
	if !bytes.Equal(part, world.Pool(1, world.HealthPool, 100, 75)) {
		t.Fatal("late viewer's health snapshot is stale")
	}
	created, err := m.objectCreate(0, uint32(r.Placeable), r.Object)
	if err != nil || !slices.Contains(created.Declared, 51) {
		t.Fatalf("late object create lost its health component: %v", err)
	}
	m.players[0].out = nil
	m.scriptHealth(r.Entity(), -25)
	if len(boxes[0].entities) != 2 || len(boxes[1].entities) != 3 {
		t.Fatal("health publication did not respect disconnected and connected viewers")
	}
}
