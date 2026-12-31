// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"bytes"
	"reflect"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	gameworld "openwatch/internal/game/world"
)

func healthObject(t *testing.T) *Runner {
	t.Helper()
	store, err := graph.Parse([]byte(`{"bodies":{},"entities":{"0x0400000000000123":{"components":["STUHealthComponent"],"graphs":[{"graph":1}]}},
	"graphs":[{"index":1,"states":[0,1],"entries":[2],"nodes":[
	{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStateHealthPool","fields":{
	"m_isState":1,"m_healthType":0,"m_amount":{"$":"STUConfigVarFloat","m_value":100},
	"m_out_curPoolHealth":{"$":"STUConfigVarDynamic","m_identifier":66,"m_global":0}}},
	{"pos":1,"rid":1,"state":1,"remote":-1,"class":"STUStatescriptStateHealthPool","fields":{
	"m_isState":1,"m_healthType":2,"m_amount":{"$":"STUConfigVarFloat","m_value":20},
	"m_transient":{"$":"STUConfigVarBool","m_value":true},
	"m_recoverable":{"$":"STUConfigVarBool","m_value":false}}},
	{"pos":2,"rid":2,"state":null,"remote":-1,"class":"STUStatescriptEntry","fields":{
	"m_outPlug":{"$":"STUStatescriptOutputPlug","links":[[0,"m_beginPlug"]]}}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	r, err := Start(Object{Placeable: 7, Definition: 0x0400000000000123, Graphs: []Graph{{Index: 1}}}, Config{Graphs: store, Names: scripttest.Names()})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestHostedObjectHealthPoolsFollowTheirStates(t *testing.T) {
	r := healthObject(t)
	r.Step(0)
	check := func(want driver.Pools) {
		t.Helper()
		got, known := r.Pools()
		if !known || !reflect.DeepEqual(got, want) {
			t.Fatalf("object pools %+v, known %v; want %+v", got, known, want)
		}
	}
	check(driver.WholePools([3]float64{100}, [3]float64{100}))
	if !r.ScriptHealth(-35) {
		t.Fatal("object refused script damage")
	}
	check(driver.WholePools([3]float64{65}, [3]float64{100}))
	inst := r.Roots[0]
	inst.State(1).Begin(0)
	if !r.ScriptHealth(-10) {
		t.Fatal("object refused shield damage")
	}
	_, handle, known := r.health.vitals.PoolLeft(inst.State(1), gameworld.ShieldsPool)
	if !known || handle == 0 {
		t.Fatal("temporary shields have no pool handle")
	}
	check(driver.Pools{
		Now: [3]float64{65, 0, 10}, Most: [3]float64{100, 0, 10},
		FlaggedNow: [3]float64{65}, FlaggedMost: [3]float64{100},
		Named: []driver.NamedPart{{ID: handle, Kind: gameworld.ShieldsPool, Now: 10, Most: 10, Temporary: true}},
	})
	inst.State(1).End(false)
	check(driver.WholePools([3]float64{65}, [3]float64{100}))
	r.Step(1)
	if value := inst.FindVar(expr.InstanceScope, 66, false); value == nil || expr.Float(value.Value()) != 65 {
		t.Fatalf("HealthPool did not publish its remainder: %v", value)
	}
	inst.State(0).End(false)
	check(driver.Pools{})
	inst.State(0).Begin(0)
	check(driver.WholePools([3]float64{100}, [3]float64{100}))
	if !r.ScriptHealth(-100) || !r.Dead || r.Comp.EntityVar(253, false).Value() != expr.F32(0) {
		t.Fatal("lethal damage did not publish object death")
	}
	r.ScriptHealth(100)
	check(driver.WholePools([3]float64{0}, [3]float64{100}))
	fresh := healthObject(t)
	fresh.Step(0)
	if pools, _ := fresh.Pools(); pools.Now[0] != 100 || fresh.Dead {
		t.Fatal("fresh object inherited the prior run's death or health")
	}
}

func TestHostedObjectWorldReadsItsOwnCurrentAndMaximumPools(t *testing.T) {
	r := healthObject(t)
	r.Step(0)
	r.ScriptHealth(-25)
	inst := r.Roots[0]
	for class, want := range map[string]float64{"STUConfigVarGetEntityHealth": 75, "STUConfigVarGetEntityMaxHealth": 100, "STUConfigVarGetEntityCombinedMaxHealth": 100} {
		configuration := expr.Config{"$": class, "m_entity": expr.Entity{ID: r.Entity()},
			"m_healthType": map[string]any{"$": "STUConfigVarHealthType", "m_healthType": 0}}
		if value := inst.Evaluate(configuration, nil); value != expr.F32(want) {
			t.Fatalf("%s = %v, want %v", class, value, want)
		}
	}
}

func TestHostedObjectDeathIsVisibleToItsNativeFilter(t *testing.T) {
	r := healthObject(t)
	r.Step(0)
	configuration := expr.Config{"$": expr.FilterClass, "m_entity": expr.Entity{ID: r.Entity()},
		"m_filter": map[string]any{"$": "STUConfigVarFilter", "m_acceptBitmask": 0x3FFFFFFF, "m_requiresBitmask": DeadBit}}
	if value := r.Roots[0].Evaluate(configuration, nil); value != false {
		t.Fatalf("living object passes dead filter: %v", value)
	}
	r.ScriptHealth(-100)
	if value := r.Roots[0].Evaluate(configuration, nil); value != true {
		t.Fatalf("dead object fails native dead filter: %v", value)
	}
}

func TestHostedObjectHealthUpdateClearsAnEndedTemporaryPart(t *testing.T) {
	r := healthObject(t)
	r.Step(0)
	r.HealthUpdate()
	r.Roots[0].State(1).Begin(0)
	started, _ := r.HealthUpdate()
	slot := gameworld.ShieldsPool*gameworld.PoolsPerKind + 1
	if started.Values[slot] == nil {
		t.Fatal("temporary shield part missing from health update")
	}
	r.Roots[0].State(1).End(false)
	ended, _ := r.HealthUpdate()
	part, ok := ended.Values[slot].([]byte)
	if !ok || !bytes.Equal(part, gameworld.Pool(0, gameworld.ShieldsPool, 0, 0)) {
		t.Fatal("ended temporary shield part was not explicitly cleared for clients")
	}
}

func TestHostedObjectDeliversDeathToItsOriginalEntryOnce(t *testing.T) {
	r := healthObject(t)
	r.Step(0)
	store, err := graph.Parse([]byte(`{"bodies":{},"graphs":[{"index":2,"states":[],"entries":[0],"nodes":[
	{"pos":0,"rid":0,"state":null,"remote":-1,"class":"STUStatescriptEntryGameMessage","fields":{
	"m_gameMessage":{"$":"STUConfigVarGameMessage","m_gameMessage":"0x024000000000003E"},
	"m_outPlug":{"$":"STUStatescriptOutputPlug","links":[[1,"m_inPlug"]]}}},
	{"pos":1,"rid":1,"state":null,"remote":-1,"class":"STUStatescriptActionSetVar","fields":{
	"m_isAction":1,"m_out_Var":{"$":"STUConfigVarDynamic","m_identifier":77,"m_global":0},
	"m_value":{"$":"STUConfigVarExpressionTyped","m_expression":{"m_floatLiterals":[1],
	"m_dynamicVars":[{"$":"STUConfigVarDynamic","m_identifier":77,"m_global":0}],"m_opcodes":[8,0,6,0,23,0]}}}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	listener := store.Graph(2)
	inst, err := r.Comp.Create(listener, runtime.NoID, nil, -1, []runtime.VarValue{{Scope: expr.InstanceScope, ID: 77, Value: expr.I32(0)}}, true)
	if err != nil {
		t.Fatal(err)
	}
	r.Step(1)
	r.ScriptHealth(-100)
	r.ScriptHealth(-100)
	r.Step(2)
	if got := expr.Int(inst.FindVar(expr.InstanceScope, 77, false).Value()); got != 1 {
		t.Fatalf("original death entry fired %d times, want once", got)
	}
}
