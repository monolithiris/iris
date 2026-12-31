// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
)

func TestMadeRemoteNodesFollowGraphOrderAndNewStates(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[{
		"index":1,"states":[0,1,2],"remote":[2,0],
		"nodes":[
			{"pos":0,"state":0,"remote":1,"class":"STUStatescriptStateWait","fields":{"m_isState":1}},
			{"pos":1,"state":1,"remote":-1,"class":"STUStatescriptStateWait","fields":{"m_isState":1}},
			{"pos":2,"state":2,"remote":0,"class":"STUStatescriptStateWait","fields":{"m_isState":1}}
		]
	}]}`))
	if err != nil {
		t.Fatal(err)
	}
	g := store.Graph(1)
	comp := NewComponent(Config{Names: scripttest.Names(), Registry: NewRegistry(), Graphs: store})
	inst := newInstance(comp, 1, g, nil, -1)
	inst.State(1)
	if got := inst.MadeRemoteNodes(); len(got) != 0 {
		t.Fatalf("local state appeared in remote nodes: %v", got)
	}
	inst.State(0)
	if got := inst.MadeRemoteNodes(); !slices.Equal(got, g.RemoteStates()[1:]) {
		t.Fatalf("remote nodes after one creation: %v", got)
	}
	inst.State(2)
	if got := inst.MadeRemoteNodes(); len(got) != 2 || !slices.Equal(got, g.RemoteStates()) {
		t.Fatalf("remote nodes after both creations: %v", got)
	}
}

// Catches: StatesWhere giving the states of before one was made.
func TestStatesWhereFindsAStateMadeSince(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[{
		"index":1,"states":[0,1,2],
		"nodes":[
			{"pos":0,"state":0,"class":"STUStatescriptStateWait","fields":{"m_isState":1}},
			{"pos":1,"state":1,"class":"STUStatescriptStateWait","fields":{"m_isState":1}},
			{"pos":2,"state":2,"class":"STUStatescriptStateWait","fields":{"m_isState":1}}
		]
	}]}`))
	if err != nil {
		t.Fatal(err)
	}
	comp := NewComponent(Config{Names: scripttest.Names(), Registry: NewRegistry(), Graphs: store})
	inst := newInstance(comp, 1, store.Graph(1), nil, -1)
	comp.instances.set(1, inst)
	odd := func() (at []int) {
		for _, s := range comp.StatesWhere("not the second", func(s *State) bool { return s.Index != 1 }) {
			at = append(at, s.Index)
		}
		slices.Sort(at)
		return at
	}
	inst.State(0)
	inst.State(1)
	if got := odd(); !slices.Equal(got, []int{0}) || !slices.Equal(odd(), got) {
		t.Fatalf("states %v, want 0", got)
	}
	inst.State(2)
	if got := odd(); !slices.Equal(got, []int{0, 2}) {
		t.Fatalf("states %v after one more was made, want 0 and 2", got)
	}
}
