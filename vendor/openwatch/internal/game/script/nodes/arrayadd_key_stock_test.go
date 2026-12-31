// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
)

// Catches ArrayAdd (STUStatescriptActionArrayAdd) ignoring m_key: a set key upserts {key, m_value} as one
// entry; an int key adds nothing; an index over 200 adds nothing.
func TestArrayAddKeyUpsertsAndIndexCap(t *testing.T) {
	t.Parallel()
	const list, key, items = 7301, 7302, 7303
	ref := expr.VarRef{Scope: expr.InstanceScope, ID: list}
	inst := arrayTestInstance(t)
	e := expr.Entity{ID: 0xA0000200}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: key}, true, e)
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: items}, true, expr.Array{1, 2})
	add := func(fields expr.Config) {
		fields[stuname.M_out_Array] = dynVar(list)
		arrayAdd(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayAdd, Fields: fields}, nil)
	}
	value := func() expr.Value { return inst.FindVar(ref.Scope, ref.ID, true).Value() }

	add(expr.Config{"m_key": intLit(3), "m_value": intLit(5)})
	if v := value(); v != nil {
		if a, ok := v.(expr.Array); !ok || len(a) != 0 {
			t.Fatalf("ArrayAdd with an int key: %v, want nothing added", v)
		}
	}
	add(expr.Config{"m_key": dynVar(key), "m_value": dynVar(items)})
	m, ok := value().(expr.Map)
	if !ok || len(m.Items) != 1 || !expr.Same(m.Items[0].Key, e) {
		t.Fatalf("ArrayAdd with an entity key: %v, want one keyed entry", value())
	}
	if a, isList := m.Items[0].Value.(expr.Array); !isList || len(a) != 2 {
		t.Fatalf("keyed entry value %v, want the list [1 2] as one value", m.Items[0].Value)
	}
	add(expr.Config{"m_key": dynVar(key), "m_value": intLit(9)})
	if m, _ = value().(expr.Map); len(m.Items) != 1 || expr.Int(m.Items[0].Value) != 9 {
		t.Fatalf("ArrayAdd with the same key: %v, want the entry overwritten with 9", value())
	}

	inst.Write(ref, true, expr.Array{1})
	add(expr.Config{"m_value": intLit(5), "m_index": intLit(201)})
	if a, _ := value().(expr.Array); len(a) != 1 {
		t.Fatalf("ArrayAdd at index 201: %v, want nothing added (count cap 200)", value())
	}
	add(expr.Config{"m_value": intLit(5), "m_index": intLit(200)})
	if a, _ := value().(expr.Array); len(a) != 2 {
		t.Fatalf("ArrayAdd at index 200: %v, want appended", value())
	}
}
