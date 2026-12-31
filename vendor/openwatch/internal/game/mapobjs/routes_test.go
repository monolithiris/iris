// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/testutil"
)

func TestNoGraphDataHasNoRoutesAndNoVolumes(t *testing.T) {
	for what, r := range map[string]*Routes{"no graph data": RoutesOf(nil), "no routes": nil} {
		_, payload := r.Payload(1, 1)
		_, _, follower := r.FollowerRoute(1, 1)
		if payload || follower || r.Payloads(1) != nil || r.Followers(1) != nil {
			t.Errorf("%s: something has a route", what)
		}
	}
	if v := volumesOf(nil); v == nil || len(v) != 0 {
		t.Errorf("the volumes of no graph data are %#v, want an empty map", v)
	}
	if v := (*Table)(nil).EveryVolume(1); v != nil {
		t.Errorf("a nil table has the volumes %v", v)
	}
}

// line is a table of one map (1) with a payload 5 that goes along the waypoints 1, 2 and 3.
func line(graphs *graph.Store, objects ...Object) *Table {
	set := &props.RouteSet{
		Waypoints: []waypoint{{Placeable: 1, UUID: "a", Next: "b", C: props.Vec{10}}, {Placeable: 2, UUID: "b", Next: "c", C: props.Vec{10}, D: props.Vec{10}},
			{Placeable: 3, UUID: "c", D: props.Vec{20}}},
		Payloads:  []payload{{Placeable: 9, Start: "gone"}, {Placeable: 5, Start: "a"}},
		Followers: []Follower{{Placeable: 8}, {Placeable: 4}, {Placeable: 6}},
	}
	return &Table{graphs: graphs, routes: &Routes{maps: map[uint64]*mapRoutes{1: indexRoutes(set)}}, built: map[uint64]*mapSet{1: {objects: objects}}}
}

func TestPayloadsAndFollowersAscend(t *testing.T) {
	r := line(nil).Routes()
	if got := r.Payloads(1); !slices.Equal(got, []int{5, 9}) {
		t.Errorf("payloads %v, want 5 and 9 (which has no chain)", got)
	}
	if got := r.Followers(1); !slices.Equal(got, []int{4, 6, 8}) {
		t.Errorf("followers %v, want 4, 6, 8", got)
	}
	if r.Payloads(2) != nil || r.Followers(2) != nil {
		t.Error("an unknown map has routes")
	}
}

func TestPhasesEnded(t *testing.T) {
	// graph 1 writes the entity's 0x2934 (10548), graph 2 an instance variable of that id
	store, err := graph.Parse([]byte(`{"graphs":[
		{"index":1,"states":[],"entries":[],"nodes":[{"pos":0,"rid":0,"state":null,"remote":-1,"class":"STUStatescriptActionSetVar",
			"fields":{"m_out_Var":{"$":"STUConfigVarDynamic","m_identifier":10548,"m_global":1}}}]},
		{"index":2,"states":[],"entries":[],"nodes":[{"pos":0,"rid":0,"state":null,"remote":-1,"class":"STUStatescriptActionSetVar",
			"fields":{"m_out_Var":{"$":"STUConfigVarDynamic","m_identifier":10548,"m_global":0}}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	table := line(store)
	two := map[int]any{0x2934: 2}
	for _, c := range []struct {
		what   string
		graphs []Graph
		want   []int
	}{
		{"its own number", []Graph{{Index: 1, Vars: two}}, []int{2}},
		{"no number", []Graph{{Index: 1}}, []int{0}},
		{"two graphs", []Graph{{Index: 1, Vars: two}, {Index: 1}}, []int{2, 0}},
		{"an instance variable", []Graph{{Index: 2, Vars: two}}, nil},
		{"a graph the data lacks", []Graph{{Index: 3, Vars: two}}, nil},
	} {
		if got := table.PhasesEnded(Object{Graphs: c.graphs}); !slices.Equal(got, c.want) {
			t.Errorf("%s: phases %v, want %v", c.what, got, c.want)
		}
	}
	if got := line(nil).PhasesEnded(Object{Graphs: []Graph{{Index: 1}}}); got != nil {
		t.Errorf("without graph data phases %v end", got)
	}
}

func TestARouteWithoutAPhaseEnd(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	table := line(store, Object{Placeable: 3, Graphs: []Graph{{Index: 7}}}, Object{Placeable: 2, Graphs: []Graph{{Index: 7}}}, Object{Placeable: 1})
	cfg, ok := table.PayloadConfig(1, 0, Object{Placeable: 5}, Config{})
	if !ok || cfg.PhaseEnds == nil || len(cfg.PhaseEnds) != 0 {
		t.Errorf("a route no phase ends on: %v, phase ends %#v; want an empty map", ok, cfg.PhaseEnds)
	}
	var on []uint32
	for _, e := range cfg.Events {
		on = append(on, e.Entity&^0x80000000)
	}
	if !slices.Equal(on, []uint32{2, 3}) { // 1 runs no graph
		t.Errorf("event waypoints %v, want 2 and 3", on)
	}
	if _, ok := table.PayloadConfig(1, 0, Object{Placeable: 6}, Config{}); ok {
		t.Error("an object off every route has one")
	}
}

// On an Escort map the phases 0 and later end along the route; a Hybrid's phase 0 ends at the capture, which is not on it.
func TestThePhaseEndsOfTheGamesPayloads(t *testing.T) {
	table, err := LoadTable(testutil.DataDir(t), scripttest.Graphs(t), scripttest.Names())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		mapGUID, mode uint64
		first         int
	}{{guidname.MapDorado, guidname.ModeEscort, 0}, {guidname.MapKingsRow, guidname.ModeHybrid, 1}} {
		judged := false
		objects := table.Objects(c.mapGUID, c.mode)
		for _, o := range objects {
			cfg, ok := table.PayloadConfig(c.mapGUID, c.mode, o, Config{})
			if !ok || len(cfg.PhaseEnds) == 0 {
				continue
			}
			judged = true
			var last float32
			for phase := c.first; phase < c.first+len(cfg.PhaseEnds); phase++ {
				at, has := cfg.PhaseEnds[phase]
				if !has || at <= last {
					t.Errorf("map %X: phase ends %v, want them ascending from phase %d", c.mapGUID, cfg.PhaseEnds, c.first)
				}
				last = at
			}
			if !slices.IsSortedFunc(cfg.Events, func(a, b runtime.RouteEvent) int { return int(a.Distance - b.Distance) }) {
				t.Errorf("map %X: the event waypoints do not ascend: %v", c.mapGUID, cfg.Events)
			}
			for _, e := range cfg.Events {
				if !slices.ContainsFunc(objects, func(o Object) bool { return o.Entity() == e.Entity && len(o.Graphs) > 0 }) {
					t.Errorf("map %X: the event waypoint %08X is no object with a graph", c.mapGUID, e.Entity)
				}
			}
		}
		if !judged {
			t.Errorf("map %X has no payload with phase ends", c.mapGUID)
		}
	}
}
