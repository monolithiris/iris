// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// A SetVar with m_index writes the element as the client's path store does: a negative index writes nothing (tests
// the index before the path), an index of 1000 or more ends the path with nothing written, a value that is no list
// is dropped for an empty list, and a list shorter than the index grows with elements that read Int 0.
func TestASetVarWithAnIndexWritesAsTheClientsPathStore(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		before expr.Value
		index  int
		want   expr.Value
	}{
		{"past the end", expr.Array{7}, 3, expr.Array{7, 0, 0, 9}},
		{"not a list", 5, 1, expr.Array{0, 9}},
		{"negative", expr.Array{7}, -1, expr.Array{7}},
		{"1000", expr.Array{7}, 1000, expr.Array{7}},
	} {
		c, inst := rigOn(t, &runtime.BaseWorld{}, nil,
			node(0, -1, "STUStatescriptActionSetVar", `, "m_isAction": 1, "m_out_Var": `+dynamicVar(5)+`, "m_value": `+intVar(9)+
				`, "m_index": `+intVar(tc.index)))
		writeVar(inst, 5, tc.before)
		inst.RunNode(inst.Graph.Node(0), nil)
		c.RunFrame(1, nil)
		if got := varOf(inst, 5); !expr.Same(got, tc.want) {
			t.Errorf("%s: the variable is %v, want %v", tc.name, got, tc.want)
		}
	}
}
