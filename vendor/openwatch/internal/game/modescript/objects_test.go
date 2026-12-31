// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

const placedMap uint64 = 0x0800000000000001

var placedMode = graph.Mode{Identifiers: []uint64{0x10}}

func TestTheObjectsAndPointsOfAMode(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[],
		"maps":{"0x0800000000000001":[
			{"index":7,"definition":"0x0400000000000001","identifier":"0x0","graphs":[{"graph":5},{"graph":6}]},
			{"index":3,"definition":"0x0400000000000001","identifier":"0x0","graphs":[]},
			{"index":1,"definition":"0x0400000000000002","identifier":"0x10","graphs":[{"graph":5}]},
			{"index":2,"definition":"0x0400000000000002","identifier":"0x11","graphs":[{"graph":5}]}]},
		"points":{"0x0800000000000001":[
			{"index":9,"definition":"0x0400000000000003","identifier":"0x0","position":[1,2,3],"rotation":[0,1,0,0],"tags":["0x2AB"],"teams":[1],
				"area":[{"rotation":[0,0,0,1],"centre":[1,2,3],"half":[4,5,6]}]},
			{"index":4,"identifier":"0x11"}]},
		"clientPoints":{"0x0800000000000001":[{"index":2,"identifier":"0x10"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	var got []uint32
	objects := MapObjects(store, scripttest.Names(), placedMode, placedMap, 100)
	for _, o := range objects {
		got = append(got, o.Entity)
	}
	if want := []uint32{0x8000006B, 0x80000065}; !reflect.DeepEqual(got, want) {
		t.Fatalf("objects %X, want %X: those of the mode that run a graph, in chunk order", got, want)
	}
	if o := objects[0]; o.Definition != 0x0400000000000001 || len(o.Graphs) != 2 || o.Graphs[0].Graph != 5 || o.Graphs[1].Graph != 6 {
		t.Errorf("the first object is %+v, want both graphs, though the data holds neither", o)
	}
	points := MapPoints(store, placedMode, placedMap, 100)
	if len(points) != 2 || points[1].Entity != 0x80000066 {
		t.Fatalf("points %+v, want the server's and then the clients'", points)
	}
	want := Point{Entity: 0x8000006D, Definition: 0x0400000000000003, Position: expr.Vec3{X: 1, Y: 2, Z: 3}, Rotation: [4]float64{0, 1, 0, 0},
		Tags: []uint64{0x2AB}, Teams: []int{1}, Area: []graph.Box{{Rotation: [4]float64{0, 0, 0, 1}, Centre: [3]float64{1, 2, 3}, Half: [3]float64{4, 5, 6}}}}
	if !reflect.DeepEqual(points[0], want) {
		t.Errorf("the first point is %+v\nwant %+v", points[0], want)
	}
	if MapObjects(store, scripttest.Names(), placedMode, 1, 100) != nil || MapPoints(store, placedMode, 1, 100) != nil {
		t.Error("an unknown map has objects or points")
	}
}

func TestOverrides(t *testing.T) {
	plain := func(id string, v int) data.Object {
		return data.Object{"m_decl": id, "m_value": data.Object{"$": "STUConfigVarInt", "m_value": v}}
	}
	reference := func(id string, placeable any) data.Object {
		value := data.Object{"$": "STUConfigVarEntityReference"}
		if placeable != nil {
			value["m_placeable"] = placeable
		}
		return data.Object{"m_decl": id, "m_value": value}
	}
	number := func(id, v int) runtime.VarValue { return runtime.VarValue{Scope: expr.InstanceScope, ID: id, Value: v} }
	entity := func(id int, e uint32) runtime.VarValue {
		return runtime.VarValue{Scope: expr.InstanceScope, ID: id, Value: expr.Entity{ID: e}}
	}
	const a, b, c = "0x0E70000000000001", "0x0E70000000000002", "0x0E70000000000003"
	for _, x := range []struct {
		what    string
		entries data.List
		want    []runtime.VarValue
	}{
		{"none", nil, nil},
		{"plain alone, the last wins", data.List{plain(a, 1), plain(b, 2), plain(a, 3)}, []runtime.VarValue{number(1, 3), number(2, 2)}},
		{"a reference alone goes last", data.List{reference(c, 5), plain(a, 1)}, []runtime.VarValue{number(1, 1), entity(3, 0x80000069)}},
		{"a reference after the plain value", data.List{plain(a, 1), plain(b, 2), reference(a, 5)}, []runtime.VarValue{entity(1, 0x80000069), number(2, 2)}},
		{"a reference before the plain value", data.List{reference(a, 5), plain(a, 1), plain(b, 2)}, []runtime.VarValue{entity(1, 0x80000069), number(2, 2)}},
		{"a reference to nothing", data.List{plain(a, 1), reference(a, nil), reference(b, nil)}, []runtime.VarValue{number(1, 1)}},
		{"the last reference counts", data.List{reference(a, 5), reference(a, 6)}, []runtime.VarValue{entity(1, 0x8000006A)}},
		{"the last reference counts when it names nothing", data.List{reference(a, 5), reference(a, nil)}, nil},
	} {
		if got := overrides(graph.BodyGraph{Overrides: x.entries}, 100, nil, scripttest.Names()); !reflect.DeepEqual(got, x.want) {
			t.Errorf("%s: %+v, want %+v", x.what, got, x.want)
		}
	}
}
