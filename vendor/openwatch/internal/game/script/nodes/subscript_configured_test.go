// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: a mission card whose graph comes through a variable making no child. Storm Rising's flow 0x1954 gives its first card
// (n5, STUStatescriptStateAIMissionFlowObjective) the config var #18047, a schema value its mission record launched it with: a
// graph with overrides (0x1279 and its values). The card read only a literal graph with overrides, so it made nothing and the
// mission never left its first card.
func TestACardMakesTheGraphItsConfigurationVariableGives(t *testing.T) {
	store := scripttest.Graphs(t)
	flow := store.Graph(0x1954)
	if flow == nil || store.Graph(0x1279) == nil {
		t.Skip("graphs 0x1954 / 0x1279 not in the data")
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	card := expr.Map{Items: []expr.MapItem{
		{Key: expr.Asset{GUID: guidname.IdentifierGraphOverridesKey}, Value: expr.Asset{GUID: 0x0580000000001279}},
		{Key: expr.Asset{GUID: 0x0D800000000031D9}, Value: expr.F32(0)},
	}}
	players := c.EntityVar(8892, true) // 0x197B's players (n15), which 0x1954 waits for (n4 -> n2 -> n1)
	players.SetBase(expr.Array{expr.Entity{ID: 2}})
	root, err := c.Create(flow, runtime.NoID, nil, -1, []runtime.VarValue{{Scope: expr.InstanceScope, ID: 18047, Value: card}}, true)
	if err != nil {
		t.Fatal(err)
	}
	for frame := range 3 {
		c.RunFrame(frame, nil)
	}
	var child *runtime.Instance
	for _, inst := range c.Instances() {
		if inst.Parent == root && inst.Graph.Index == 0x1279 {
			child = inst
		}
	}
	if child == nil {
		t.Fatal("the first card made no child 0x1279")
	}
	if v := child.FindVar(expr.InstanceScope, 0x31D9, false); v == nil || v.Value() != expr.F32(0) {
		t.Errorf("the card's value 0x31D9 did not reach its child: %v", v)
	}
}
