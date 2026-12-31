// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"testing"

	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/testutil"
)

// A component schema is visible through entity.#member before its graphs run.
// It is shared by its graphs and separate from their instance overrides. The
// map's value overrides the definition's; placed references use the map base.
func TestPlacedComponentSchemaReachesBothObjectHosts(t *testing.T) {
	const world = 0x0800000000000F00
	store, err := graph.Parse([]byte(`{"bodies":{},"graphs":[
	{"index":1,"states":[],"entries":[],"nodes":[]},
	{"index":2,"states":[],"entries":[],"nodes":[]}],
	"modes":{"0x0230000000000F00":{"graph":1,"type":3,"teams":[]}},
	"entities":{"0x0400000000000123":{"graphs":[{"graph":2}],"componentFields":{
	"STUStatescriptComponent":{"m_initialGlobalValues":{"m_entries":[
	{"m_decl":"0x0D80000000000042","m_value":{"$":"STUConfigVarInt","m_value":1}}]}}}}},
	"maps":{"0x0800000000000F00":[{"index":3,"definition":"0x0400000000000123","graphs":[{"graph":2}],
	"entity_schema":[
	{"m_decl":"0x0D8000000000464B","m_value":{"$":"STUConfigVarAIMission","m_resourceKey":null,"m_mission":"0x0308000000000001"}},
	{"m_decl":"0x0D80000000000042","m_value":{"$":"STUConfigVarInt","m_value":2}},
	{"m_decl":"0x0D800000000032F6","m_value":{"$":"STUConfigVarEntityReference","m_placeable":5}}]}]},
	"firstEntities":{"0x0800000000000F00":100}}`))
	if err != nil {
		t.Fatal(err)
	}
	names := scripttest.Names()
	mode, _ := store.Mode(madeMode)
	objects := MapObjects(store, names, mode, world, 100)
	run, err := Start(Config{Mode: madeMode, Entity: 1, Graphs: store, Names: names, Objects: objects})
	if err != nil {
		t.Fatal(err)
	}
	check := func(comp *runtime.Component) {
		t.Helper()
		if comp == nil {
			t.Fatal("placed component was not created")
		}
		for id, want := range map[int]expr.Value{0x464B: expr.Asset{GUID: 0x0308000000000001}, 0x42: expr.I32(2), 0x32F6: expr.Entity{ID: 0x80000069}} {
			if value := comp.EntityVar(id, false); value == nil || !expr.Equal(value.Value(), want) {
				t.Fatalf("entity schema %X = %v, want %v", id, value, want)
			}
		}
	}
	check(run.Object(0x80000067))
	table, err := mapobjs.LoadTable(testutil.DataDir(t), store, names)
	if err != nil {
		t.Fatal(err)
	}
	list := table.Objects(world, madeMode)
	if len(list) != 1 {
		t.Fatalf("map object table has %d objects", len(list))
	}
	object, err := mapobjs.Start(list[0], mapobjs.Config{Graphs: store, Names: names})
	if err != nil {
		t.Fatal(err)
	}
	check(object.Comp)
}

func TestPlacedGraphArrayOverridesReachBothObjectHosts(t *testing.T) {
	const world = 0x0800000000000F00
	store, err := graph.Parse([]byte(`{"bodies":{},"graphs":[
	{"index":1,"states":[],"entries":[],"nodes":[]},
	{"index":2,"states":[],"entries":[],"nodes":[]}],
	"modes":{"0x0230000000000F00":{"graph":1,"type":3,"teams":[]}},
	"maps":{"0x0800000000000F00":[{"index":3,"definition":"0x0400000000000123","graphs":[{"graph":2,"m_overrides":[
	{"m_decl":"0x0D8000000000490A","m_value":{"$":"STUConfigVarArray","m_configVars":[
	{"$":"STUConfigVarEntityReference","m_placeable":5},
	{"$":"STUConfigVarArray","m_configVars":[{"$":"STUConfigVarEntityReference","m_placeable":9}]}]}}]}]}]},
	"firstEntities":{"0x0800000000000F00":100}}`))
	if err != nil {
		t.Fatal(err)
	}
	names := scripttest.Names()
	mode, _ := store.Mode(madeMode)
	objects := MapObjects(store, names, mode, world, 100)
	run, err := Start(Config{Mode: madeMode, Entity: 1, Graphs: store, Names: names, Objects: objects})
	if err != nil {
		t.Fatal(err)
	}
	check := func(comp *runtime.Component) {
		t.Helper()
		if comp == nil || comp.Running(2) == nil {
			t.Fatal("placed graph did not start")
		}
		got := comp.Running(2).Context(nil).Var(expr.InstanceScope, 0x490A)
		want := expr.Array{expr.Entity{ID: 0x80000069}, expr.Entity{ID: 0x8000006D}}
		if !expr.Same(got, want) {
			t.Errorf("placed graph override = %#v, want %#v", got, want)
		}
	}
	check(run.Object(0x80000067))
	table, err := mapobjs.LoadTable(testutil.DataDir(t), store, names)
	if err != nil {
		t.Fatal(err)
	}
	list := table.Objects(world, madeMode)
	if len(list) != 1 {
		t.Fatalf("map object table has %d objects", len(list))
	}
	object, err := mapobjs.Start(list[0], mapobjs.Config{Graphs: store, Names: names})
	if err != nil {
		t.Fatal(err)
	}
	check(object.Comp)
}
