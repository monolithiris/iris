// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
)

// A map object's world answers STUConfigVarGetMasterEntity and STUConfigVarGetEntityFacingVector as the client's evaluators do:
// the master is the first entity with the mode component whoever
// asks; the facing of an entity without a view is its transform's forward axis, +Z turned by its
// rotation; an entity the world does not place has no value. Both had no unanswered ask in the census (batch 3).
func TestAMapObjectsWorldAnswersTheMasterAndTheFacingAsTheClient(t *testing.T) {
	store, err := graph.Parse([]byte(`{"bodies":{},"entities":{},"graphs":[
	{"index":1,"states":[],"entries":[0],"nodes":[
	{"pos":0,"rid":0,"state":null,"remote":-1,"class":"STUStatescriptEntry","fields":{
	"m_outPlug":{"$":"STUStatescriptOutputPlug","links":[[1,"m_inPlug"]]}}},
	{"pos":1,"rid":1,"state":null,"remote":-1,"class":"STUStatescriptActionSetVar","fields":{"m_isAction":1,
	"m_out_Var":{"$":"STUConfigVarDynamic","m_identifier":10,"m_global":0},"m_value":{"$":"STUConfigVarGetMasterEntity"},
	"m_outPlug":{"$":"STUStatescriptOutputPlug","links":[[2,"m_inPlug"]]}}},
	{"pos":2,"rid":2,"state":null,"remote":-1,"class":"STUStatescriptActionSetVar","fields":{"m_isAction":1,
	"m_out_Var":{"$":"STUConfigVarDynamic","m_identifier":11,"m_global":0},
	"m_value":{"$":"STUConfigVarGetEntityFacingVector","m_entity":{"$":"STUConfigVarGetOwner"}},
	"m_outPlug":{"$":"STUStatescriptOutputPlug","links":[[3,"m_inPlug"]]}}},
	{"pos":3,"rid":3,"state":null,"remote":-1,"class":"STUStatescriptActionSetVar","fields":{"m_isAction":1,
	"m_out_Var":{"$":"STUConfigVarDynamic","m_identifier":12,"m_global":0},
	"m_value":{"$":"STUConfigVarGetEntityFacingVector","m_entity":{"$":"STUConfigVarDynamic","m_identifier":13,"m_global":0}}}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	half := math.Sqrt(0.5)
	const mode = 0x80000001
	r, err := Start(Object{Placeable: 7, Definition: 0x0400000000000123, Graphs: []Graph{{Index: 1}}, Rotation: [4]float64{0, half, 0, half}},
		Config{Graphs: store, Names: scripttest.Names(), ModeEntity: mode})
	if err != nil {
		t.Fatal(err)
	}
	r.Step(0)
	inst := r.Roots[0]
	read := func(id int) expr.Value {
		if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
			return v.Value()
		}
		return nil
	}
	if got := read(10); got != (expr.Entity{ID: mode}) {
		t.Errorf("the master %#v, want the mode entity %X", got, mode)
	}
	if got, ok := read(11).(expr.Vec3); !ok || math.Abs(got.X-1) > 1e-6 || math.Abs(got.Y) > 1e-6 || math.Abs(got.Z) > 1e-6 {
		t.Errorf("the facing of the object turned a quarter about +Y %#v, want (1, 0, 0)", read(11))
	}
	if got := read(12); got != nil {
		t.Errorf("the facing of an entity the world does not place %#v, want no value", got)
	}
}
