// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapinfo

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/testutil"
)

const (
	madeMap  uint64 = 0x0800000000000001 // has everything
	bareMap  uint64 = 0x0800000000000002 // has a first entity and nothing else
	botMap   uint64 = 0x0800000000000003 // is known by a spawner alone
	unknown  uint64 = 0x0800000000000004
	modeOne  uint64 = 0x0230000000000001 // lists the identifier 0x10
	modeTwo  uint64 = 0x0230000000000002 // lists 0x11
	straight        = `"b":[0,0,0],"up":[0,1,0]`
)

// madeStore is the graph data of the made-up maps. Graph 2 ends a phase (it writes the entity variable 0x2934 = 10548).
const madeStore = `{"bodies":{},
"graphs":[{"index":1,"states":[],"entries":[],"nodes":[]},
	{"index":2,"states":[],"entries":[],"nodes":[{"pos":0,"rid":0,"state":null,"remote":-1,"class":"STUStatescriptActionSetVar",
		"fields":{"m_isAction":1,"m_out_Var":{"$":"STUConfigVarDynamic","m_identifier":10548,"m_global":1}}}]}],
"definitions":{"0x0400000000000005":{"flags":"S"}},
"firstEntities":{"0x0800000000000001":100,"0x0800000000000002":0},
"maps":{"0x0800000000000001":[
	{"index":0,"definition":"0x0400000000000001","identifier":"0x0","position":[1.2345678,0.0005,-0.0005],"rotation":[0.0000001,0,0,1],"graphs":[{"graph":1}]},
	{"index":2,"definition":"0x0400000000000001","identifier":"0x10","graphs":[{"graph":1}]},
	{"index":3,"definition":"0x0400000000000001","identifier":"0x20","graphs":[{"graph":1}]},
	{"index":6,"definition":"0x0400000000000001","identifier":"0x0","graphs":[{"graph":1}]},
	{"index":8,"definition":"0x0400000000000001","identifier":"0x0","graphs":[{"graph":2}]},
	{"index":9,"definition":"0x0400000000000001","identifier":"0x0","graphs":[{"graph":1}]}]},
"statics":{"0x0800000000000001":[{"index":5,"definition":"0x0400000000000005","identifier":"0x0"}]},
"points":{"0x0800000000000001":[{"index":5,"definition":"0x0400000000000005","identifier":"0x0","tags":["0x2AB"],"teams":[1]}]},
"routes":{"0x0800000000000001":{"waypoints":[
		{"placeable":107,"uuid":"w1","next":"w2","a":[0,0,0],` + straight + `,"c":[10,0,0],"d":[0,0,0]},
		{"placeable":108,"uuid":"w2","next":"w3","a":[0,0,0],` + straight + `,"c":[10,0,0],"d":[10,0,0]},
		{"placeable":110,"uuid":"w3","a":[0,0,0],` + straight + `,"c":[0,0,0],"d":[20,0,0]}],
	"payloads":[{"placeable":106,"start":"w1"},{"placeable":109,"start":"w3"}],
	"followers":[{"placeable":112,"start":"w1","speed":1,"mode":2}]}},
"killVolumes":{"0x0800000000000001":[
	{"placeable":120,"identifier":"0x0","amount":100,"flags":[1,0],"area":[{"rotation":[0,0,0,1],"centre":[1,2,3],"half":[4,5,6]},
		{"shape":"sphere","centre":[1,2,3],"radius":7},{"shape":"capsule","rotation":[0,0,0,1],"centre":[1,2,3],"length":8,"radius":9}]},
	{"placeable":121,"identifier":"0x11","amount":0,"flags":[0,1],"area":[]}]}}`

func madeSource(t *testing.T) Source {
	t.Helper()
	graphs, err := graph.Parse([]byte(madeStore))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "collision_props_174.json"),
		[]byte(`{"modes":{"0x0230000000000001":["0x10"],"0x0230000000000002":["0x11"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	table, err := mapobjs.LoadTable(dir, graphs, scripttest.Names())
	if err != nil {
		t.Fatal(err)
	}
	planted := &bots.Table{}
	spawners := `{"spawners":[{"hero":"0x02E0000000000016","team":1,"identifier":"0x11","position":[1,2,3],"rotation":[0,0,0,1]}]}`
	if err := json.Unmarshal([]byte(`{"heroes":{"0x02E0000000000016":{"name":"Training Bot"}},"maps":{"0x0800000000000001":`+spawners+`,"0x0800000000000003":`+spawners+`}}`), planted); err != nil {
		t.Fatal(err)
	}
	return Source{Graphs: graphs, Table: table, Bots: planted, Modes: func(uint64) []uint64 { return []uint64{modeTwo, modeOne} }}
}

func text(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func has(t *testing.T, v any, want ...string) {
	t.Helper()
	got := text(t, v)
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("no %s in %s", w, got)
		}
	}
}

// Catches: a map the data lacks answered as an empty one, and a map known by its bots alone refused.
func TestAMapTheDataLacksIsRefused(t *testing.T) {
	s := madeSource(t)
	refused := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, ErrNoMap) {
			t.Errorf("%s: error %v, want ErrNoMap", what, err)
		}
	}
	_, err := s.Objects(unknown, nil)
	refused("objects", err)
	for _, m := range []uint64{unknown, botMap} {
		_, err = s.Routes(m)
		refused("routes", err)
		_, err = s.Volumes(m, nil)
		refused("volumes", err)
	}
	r, err := s.Objects(botMap, nil)
	if err != nil || r.FirstEntity != nil || len(r.Objects) != 1 {
		t.Fatalf("the map of a spawner: %+v, %v; want its bot alone and no first entity", r, err)
	}
	if got, want := text(t, r.Objects[0]), `{"placeable":-1,"kind":"bot","label":"Training Bot","hero":"0x02E0000000000016","position":[1,2,3],"rotation":[0,0,0,1],"graphs":[],"teams":[1],"tags":[]}`; got != want {
		t.Errorf("the bot is %s\nwant %s", got, want)
	}
}

// Catches: null where docs/ADMIN-PROTOCOL.md promises a list.
func TestEmptyListsAreWritten(t *testing.T) {
	s := madeSource(t)
	routes, err := s.Routes(bareMap)
	if err != nil {
		t.Fatal(err)
	}
	has(t, routes, `"routes":[]`)
	volumes, err := s.Volumes(bareMap, nil)
	if err != nil {
		t.Fatal(err)
	}
	has(t, volumes, `"volumes":[]`)
}

func TestObjectsOfAMadeUpMap(t *testing.T) {
	s := madeSource(t)
	r, err := s.Objects(madeMap, nil)
	if err != nil {
		t.Fatal(err)
	}
	var order []int
	for _, o := range r.Objects {
		order = append(order, o.Placeable)
	}
	if want := []int{0, 2, 3, 5, 6, 8, 9, -1}; !slices.Equal(order, want) { // 5 is in all three lists
		t.Fatalf("placeables %v, want %v", order, want)
	}
	if r.FirstEntity == nil || *r.FirstEntity != 100 {
		t.Errorf("first entity %v, want 100", r.FirstEntity)
	}
	if got, want := text(t, r.Objects[0]), `{"placeable":0,"entity":"0x80000064","kind":"graph","label":"scripted object (graph 0x1)","identifier":"0x0","position":[1.235,0.001,-0.001],"rotation":[0,0,0,1],"graphs":[1],"teams":[],"tags":[]}`; got != want {
		t.Errorf("the first object is %s\nwant %s", got, want)
	}
	has(t, r.Objects[1], `"identifier":"0x10"`, `"modes":["0x0230000000000001"]`)
	has(t, r.Objects[2], `"modes":[]`)
	has(t, r.Objects[3], `"kind":"spawn","label":"spawn point"`, `"teams":[1],"tags":["0x2AB"]`)
	has(t, r.Objects[4], `"kind":"payload","label":"payload"`)
	has(t, r.Objects[5], `"label":"checkpoint A (phase 0 ends at 10 m)"`)

	s.Modes = nil
	if r, err = s.Objects(madeMap, nil); err != nil {
		t.Fatal(err)
	}
	has(t, r.Objects[1], `"modes":[]`)
}

func TestAModeCutsTheObjectsAndVolumes(t *testing.T) {
	s := madeSource(t)
	for mode, want := range map[uint64]struct {
		objects []int
		volumes int
	}{modeOne: {[]int{0, 2, 5, 6, 8, 9}, 1}, modeTwo: {[]int{0, 5, 6, 8, 9, -1}, 2}} {
		r, err := s.Objects(madeMap, &mode)
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, o := range r.Objects {
			got = append(got, o.Placeable)
		}
		if !slices.Equal(got, want.objects) {
			t.Errorf("mode %X: placeables %v, want %v", mode, got, want.objects)
		}
		if v, err := s.Volumes(madeMap, &mode); err != nil || len(v.Volumes) != want.volumes {
			t.Errorf("mode %X: volumes %+v, %v; want %d", mode, v, err, want.volumes)
		}
	}
}

func TestRoutesOfAMadeUpMap(t *testing.T) {
	r, err := madeSource(t).Routes(madeMap)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Routes) != 2 { // the payload 109 starts at the last waypoint: no route
		t.Fatalf("%d routes, want 2: %+v", len(r.Routes), r.Routes)
	}
	// the client measures a straight 10 m as 9.667 m (path.Route)
	has(t, r.Routes[0], `"kind":"payload","placeable":6`, `"stops":[{"phase":0,"distance":9.667,"letter":"A","end":true,"placeable":8,"position":[10,0,0]}]`)
	if n := len(r.Routes[0].Points); n != 17 {
		t.Errorf("%d points on two segments, want 17", n)
	}
	has(t, r.Routes[1], `"kind":"platform","placeable":12`, `"stops":[]`)

	s := madeSource(t)
	s.Table = nil // no object ends a phase
	path, _ := madeSource(t).Table.Routes().Payload(madeMap, 106)
	if got := text(t, s.stopsOf(madeMap, 100, path)); got != "[]" {
		t.Errorf("the stops of a payload with none are %s, want []", got)
	}
}

func TestLetters(t *testing.T) {
	for phase, want := range map[int]string{0: "A", 1: "B", 25: "Z", 26: "?", -1: "?"} {
		if got := letterOf(phase); got != want {
			t.Errorf("phase %d is %q, want %q", phase, got, want)
		}
	}
}

func TestVolumesOfAMadeUpMap(t *testing.T) {
	r, err := madeSource(t).Volumes(madeMap, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"map":"0x0800000000000001","volumes":[{"placeable":20,"identifier":"0x0","amount":100,"lethal":true,"flags":[1,0],"boxes":[` +
		`{"centre":[1,2,3],"half":[4,5,6],"rotation":[0,0,0,1]},` +
		`{"shape":"sphere","centre":[1,2,3],"half":[0,0,0],"rotation":[0,0,0,1],"radius":7},` +
		`{"shape":"capsule","centre":[1,2,3],"half":[0,0,0],"rotation":[0,0,0,1],"length":8,"radius":9}]},` +
		`{"placeable":21,"identifier":"0x11","amount":0,"lethal":false,"flags":[0,1],"boxes":[]}]}`
	if got := text(t, r); got != want {
		t.Errorf("volumes %s\nwant %s", got, want)
	}
}

func installSource(t *testing.T) Source {
	t.Helper()
	graphs := scripttest.Graphs(t)
	table, err := mapobjs.LoadTable(testutil.DataDir(t), graphs, scripttest.Names())
	if err != nil {
		t.Fatal(err)
	}
	return Source{Graphs: graphs, Table: table, Bots: &bots.Table{}}
}

// Every kind of object is found in the game's own maps, and no map lists its objects out of order.
func TestTheKindsOfTheGamesObjects(t *testing.T) {
	s := installSource(t)
	left := map[string]string{
		"payload": "payload", "moving platform": "platform", "large health pad": "pad", "small health pad": "pad", "control point": "point",
		"checkpoint": "graph", "scripted object": "graph", "spawn point": "spawn", "tagged point": "spawn", "static object": "other",
	}
	for _, m := range []uint64{guidname.MapPracticeRange, guidname.MapDorado, guidname.MapKingsRow, guidname.MapIlios} {
		r, err := s.Objects(m, nil)
		if err != nil {
			t.Fatalf("map %X: %v", m, err)
		}
		if !slices.IsSortedFunc(r.Objects, func(a, b Object) int { return a.Placeable - b.Placeable }) {
			t.Errorf("map %X: the objects do not ascend", m)
		}
		for _, o := range r.Objects {
			label, _, _ := strings.Cut(o.Label, " (")
			if strings.HasPrefix(label, "checkpoint ") {
				label = "checkpoint"
			}
			if kind, open := left[label]; open {
				if o.Kind != kind {
					t.Errorf("map %X, placeable %d: a %s of kind %q, want %q", m, o.Placeable, o.Label, o.Kind, kind)
				}
				delete(left, label)
			}
		}
	}
	if len(left) > 0 {
		t.Errorf("no object was %v", left)
	}
}

// An Escort route's first phase ends at checkpoint A; a Hybrid's first phase ends at the capture, so its route begins with B. The
// points begin and end where the route's waypoints stand.
func TestTheGamesPayloadRoutes(t *testing.T) {
	s := installSource(t)
	for m, first := range map[uint64]string{guidname.MapDorado: "A", guidname.MapRoute66: "A", guidname.MapKingsRow: "B", guidname.MapNumbani: "B"} {
		r, err := s.Routes(m)
		if err != nil {
			t.Fatalf("map %X: %v", m, err)
		}
		i := slices.IndexFunc(r.Routes, func(r Route) bool { return r.Kind == "payload" && len(r.Stops) > 0 })
		if i < 0 {
			t.Errorf("map %X has no payload route with stops", m)
			continue
		}
		route := r.Routes[i]
		if route.Stops[0].Letter != first {
			t.Errorf("map %X: the first stop is %q, want %q", m, route.Stops[0].Letter, first)
		}
		for k, stop := range route.Stops {
			if stop.End != (k == len(route.Stops)-1) || k > 0 && stop.Distance < route.Stops[k-1].Distance {
				t.Errorf("map %X: stop %d of %d: %+v", m, k, len(route.Stops), stop)
			}
		}
		firstEntity, _ := s.Graphs.FirstEntity(m)
		way, _ := s.Table.Routes().Payload(m, route.Placeable+firstEntity)
		if n := way.Path.Segments(); len(route.Points) != 8*n+1 {
			t.Errorf("map %X: %d points on %d segments", m, len(route.Points), n)
		}
		ends := map[int][3]float64{} // where the waypoints' own cubics begin and, for the last segment, end
		for _, w := range s.Graphs.Routes(m).Waypoints {
			switch w.Placeable {
			case way.Waypoints[0].Placeable:
				ends[0] = [3]float64{float64(w.D[0]), float64(w.D[1]), float64(w.D[2])}
			case way.Waypoints[len(way.Waypoints)-2].Placeable:
				for k := range 3 {
					end := ends[1]
					end[k] = float64(w.A[k]) + float64(w.B[k]) + float64(w.C[k]) + float64(w.D[k])
					ends[1] = end
				}
			}
		}
		for i, at := range [2][3]float64{route.Points[0], route.Points[len(route.Points)-1]} {
			for k := range at {
				if math.Abs(at[k]-ends[i][k]) > 0.1 {
					t.Errorf("map %X: an end of the route is drawn at %v, its waypoints put it at %v", m, at, ends[i])
					break
				}
			}
		}
	}
}
