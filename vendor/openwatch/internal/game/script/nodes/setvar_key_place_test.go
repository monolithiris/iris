// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// A SetVar with a key writes the value at the entry of an equal key, which keeps its place in the map; a missing key is
// appended: the client's SetVar finds the entry with ss_value_equal and writes its value slot (+0x10 of the
// 32-byte entry), appending the key only when no entry has it.
func TestASetVarWithAKeyWritesTheEntryInPlace(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &runtime.BaseWorld{}, nil,
		node(0, -1, "STUStatescriptActionSetVar", `, "m_isAction": 1, "m_out_Var": `+dynamicVar(5)+`, "m_value": `+intVar(9)+
			`, "m_key": `+intVar(1)),
		node(1, -1, "STUStatescriptActionSetVar", `, "m_isAction": 1, "m_out_Var": `+dynamicVar(5)+`, "m_value": `+intVar(7)+
			`, "m_key": `+intVar(3)))
	writeVar(inst, 5, expr.Map{Items: []expr.MapItem{{Key: 1, Value: 10}, {Key: 2, Value: 20}}})
	inst.RunNode(inst.Graph.Node(0), nil)
	inst.RunNode(inst.Graph.Node(1), nil)
	c.RunFrame(1, nil)
	want := expr.Map{Items: []expr.MapItem{{Key: 1, Value: 9}, {Key: 2, Value: 20}, {Key: 3, Value: 7}}}
	if got := varOf(inst, 5); !expr.Same(got, want) {
		t.Fatalf("the map is %v, want %v", got, want)
	}
}
