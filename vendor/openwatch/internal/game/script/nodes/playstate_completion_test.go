// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

type completionPlayWorld struct {
	runtime.BaseWorld
	component *runtime.Component
}

func (w *completionPlayWorld) LaunchOn(entity uint32) *runtime.Component {
	if entity == w.component.Entity {
		return w.component
	}
	return nil
}

// Native play-state timer 1: when all child handles are gone,
// m_continueStateAfterChildrenStop chooses the completion plug or the state's normal finish. The normal finish follows the
// completion plug too: the class's slot 53 follows m_onAllStoppedPlug.
func TestPlayStateObservesItsChildCompletion(t *testing.T) {
	for _, completionPlug := range []bool{false, true} {
		t.Run(fmt.Sprint(completionPlug), func(t *testing.T) {
			store, err := graph.Parse([]byte(fmt.Sprintf(`{"bodies":{},"graphs":[
			{"index":1,"states":[0],"entries":[],"nodes":[
			{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStatePlayScript","fields":{
			"m_isState":1,"m_script":{"$":"STUConfigVarStatescriptGraph","m_graph":"0x0580000000000002"},
			"m_targets":{"$":"STUConfigVarGetOwner"},"m_continueStateAfterChildrenStop":{"$":"STUConfigVarBool","m_value":%t},
			"m_onAllStoppedPlug":{"$":"STUStatescriptOutputPlug","links":[[1,"m_inPlug"]]}}},
			{"pos":1,"rid":1,"state":null,"remote":-1,"class":"STUStatescriptActionSetVar","fields":{
			"m_isAction":1,"m_out_Var":{"$":"STUConfigVarDynamic","m_identifier":66,"m_global":0},
			"m_value":{"$":"STUConfigVarExpressionTyped","m_expression":{"m_floatLiterals":[1],
			"m_dynamicVars":[{"$":"STUConfigVarDynamic","m_identifier":66,"m_global":0}],"m_opcodes":[8,0,6,0,23,0]}}}}]},
			{"index":2,"states":[],"entries":[0],"nodes":[
			{"pos":0,"rid":0,"state":null,"remote":-1,"class":"STUStatescriptEntry","fields":{
			"m_outPlug":{"$":"STUStatescriptOutputPlug","links":[[1,"m_inPlug"]]}}},
			{"pos":1,"rid":1,"state":null,"remote":-1,"class":"STUStatescriptActionStopScript","fields":{"m_isAction":1}}]}]}`, completionPlug)))
			if err != nil {
				t.Fatal(err)
			}
			world := &completionPlayWorld{}
			world.component = runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), Graphs: store, Registry: nodes.New(), World: world})
			component := world.component
			parent, err := component.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatal(err)
			}
			component.RunFrame(0, nil)
			parent.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 66}, true, expr.I32(0))
			parent.State(0).Begin(0)
			for frame := 1; frame <= 8; frame++ {
				component.RunFrame(frame, nil)
			}
			if component.Running(2) != nil {
				t.Fatal("test child did not stop itself")
			}
			if parent.State(0).Active != completionPlug {
				t.Fatalf("play state active %v, want %v", parent.State(0).Active, completionPlug)
			}
			want := 1
			if got := expr.Int(parent.FindVar(expr.InstanceScope, 66, false).Value()); got != want {
				t.Fatalf("completion plug followed %d times, want %d", got, want)
			}
		})
	}
}
