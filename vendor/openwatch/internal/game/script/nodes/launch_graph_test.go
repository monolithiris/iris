// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"fmt"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/roles"
)

// Catches: a PlayScript's m_graphWithOverridesHandle override that gives nothing left out of the new instance's schema values. The client's
// evaluates m_graphWithOverridesHandle to a map and
// copies every item but the graph's into the launch, so the instance gets 0 there; a later entry for the same variable wins.
func TestLaunchGraphWritesTheZeroedValueOfAnOverrideThatGivesNothing(t *testing.T) {
	t.Parallel()
	entry := func(id uint64, value any) any {
		return data.Object{"m_decl": fmt.Sprintf("0x%016X", uint64(id)), "m_value": value}
	}
	ctx := expr.BaseContext{N: expr.NewNames(ids.Default(), roles.Default(), clientconst.Default())}
	unset := data.Object{"$": "STUConfigVarDynamic", "m_identifier": 0x77, "m_global": 0} // BaseContext: no variable
	for _, c := range []struct {
		graph uint64
		value int
	}{{0x01B0000000000ABC, 5}, {0x01B0000000000123, -2}, {0x01B00000000004F0, 900}} {
		node := &graph.Node{Class: "STUStatescriptActionPlayScript", Fields: data.Object{
			"m_script": data.Object{"$": "STUConfigVarStatescriptGraph", "m_graph": fmt.Sprintf("0x%016X", uint64(guidname.QueueGroupCaptureTheFlag))},
			"m_graphWithOverridesHandle": data.Object{"$": expr.GraphWithOverridesClass, "m_graphWithOverrides": data.Object{
				"m_graph": fmt.Sprintf("0x%016X", uint64(c.graph)),
				"m_overrides": []any{
					entry(0x01C0000000000010, unset),
					entry(0x01C0000000000011, data.Object{"$": "STUConfigVarInt", "m_value": c.value}),
					entry(0x01C0000000000012, data.Object{"$": "STUConfigVarInt", "m_value": 1}),
					entry(0x01C0000000000012, data.Object{"$": "STUConfigVarInt", "m_value": c.value}),
				},
			}},
		}}
		index, schema, ok := launchGraphIn(node, func(cfg any) expr.Value { return expr.Evaluate(cfg, ctx) })
		if !ok || index != int(c.graph&0xFFFF) {
			t.Fatalf("graph %X: got %X %v, want m_graphWithOverridesHandle's graph", c.graph, index, ok)
		}
		got := map[int]expr.Value{}
		for _, v := range schema {
			if v.Scope != expr.InstanceScope {
				t.Fatalf("scope %d", v.Scope)
			}
			got[v.ID] = v.Value
		}
		want := map[int]expr.Value{0x10: 0, 0x11: c.value, 0x12: c.value}
		if len(schema) != len(want) {
			t.Fatalf("graph %X: schema %v, want %v", c.graph, schema, want)
		}
		for id, w := range want {
			if !expr.Equal(got[id], w) {
				t.Errorf("graph %X: var %X = %v, want %v", c.graph, id, got[id], w)
			}
		}
	}
}
