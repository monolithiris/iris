// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// selfLauncher runs every PlayScript launch on one component.
type selfLauncher struct {
	runtime.BaseWorld
	comp *runtime.Component
}

func (w *selfLauncher) LaunchOn(uint32) *runtime.Component { return w.comp }

// A graph a PlayScript action plays with m_persistIfIdle 0 stops once idle; with 1 it stays: the action puts the
// node's byte +0xC4 (m_persistIfIdle) into the play record (+200), and the play queue makes the instance with the idle
// stop (flag 0x800) when it is 0, which acts on two frames past the start. Graph 2 only listens for a message.
func TestAGraphPlayedWithoutPersistIfIdleStopsWhenIdle(t *testing.T) {
	t.Parallel()
	for _, persist := range []int{0, 1} {
		store, err := graph.Parse([]byte(`{"graphs":[
		{"index":1,"states":[],"entries":[0],"nodes":[
		{"pos":0,"rid":0,"uid":0,"state":null,"remote":-1,"class":"STUStatescriptEntry","fields":{"m_isState":0,
		"m_outPlug":{"$":"STUStatescriptOutputPlug","links":[[1,"m_inPlug"]]}}},
		{"pos":1,"rid":1,"uid":1,"state":null,"remote":-1,"class":"STUStatescriptActionPlayScript","fields":{"m_isState":0,
		"m_isAction":1,"m_persistIfIdle":` + itoa(persist) + `,"m_stackingBehavior":1,
		"m_script":{"$":"STUConfigVarStatescriptGraph","m_graph":"0x0580000000000002"},"m_targets":{"$":"STUConfigVarGetOwner"}}}]},
		{"index":2,"states":[],"entries":[0],"nodes":[
		{"pos":0,"rid":0,"uid":0,"state":null,"remote":-1,"class":"STUStatescriptEntryGameMessage","fields":{"m_isState":0,
		"m_gameMessage":{"$":"STUConfigVarGameMessage","m_gameMessage":"0x0B00000000000ABC"}}}]}],"bodies":{}}`))
		if err != nil {
			t.Fatal(err)
		}
		w := &selfLauncher{}
		c := runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), Registry: nodes.New(), Graphs: store, World: w})
		w.comp = c
		if _, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true); err != nil {
			t.Fatal(err)
		}
		c.RunFrame(0, nil)
		if c.Running(2) == nil {
			t.Fatalf("m_persistIfIdle %d: the PlayScript played nothing", persist)
		}
		for frame := 1; frame <= 3; frame++ {
			c.RunFrame(frame, nil)
		}
		if running := c.Running(2) != nil; running != (persist == 1) {
			t.Errorf("m_persistIfIdle %d: the played graph runs %v after three frames idle", persist, running)
		}
	}
}
