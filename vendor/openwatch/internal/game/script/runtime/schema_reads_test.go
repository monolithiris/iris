// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
)

func TestPublicSchemaKeepsArrayDefaultsWhole(t *testing.T) {
	entries := data.List{
		data.Object{"m_decl": "0x0D80000000000001", "m_value": schemaArray(12, 34)},
		data.Object{"m_decl": "0x0D80000000000002", "m_value": schemaArray()},
		data.Object{"m_decl": "0x0D80000000000003", "m_value": schemaInt(56)},
		data.Object{"m_decl": "0x0D80000000000004"},
	}
	g := &graph.Graph{Fields: data.Object{"m_publicSchema": data.Object{"m_entries": entries}}}
	c := NewComponent(Config{Names: scripttest.Names()})
	c.PublicDefaults = true
	i, err := c.Create(g, NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int]expr.Value{1: expr.Array{12, 34}, 2: expr.Array{}, 3: 56} {
		v := i.FindVar(expr.InstanceScope, id, false)
		if v == nil || !expr.Same(v.Value(), want) {
			t.Errorf("public default #%d = %v, want %#v", id, v, want)
		}
	}
	if v := i.FindVar(expr.InstanceScope, 4, false); v != nil {
		t.Errorf("public default with no config set %v", v)
	}
}

func TestEntitySchemaReadsAnArrayByValue(t *testing.T) {
	entries := data.List{
		data.Object{"m_decl": "0x0D80000000000001", "m_value": schemaArray(12, 34)},
		data.Object{"m_decl": "0x0D80000000000002", "m_value": schemaArray()},
		data.Object{"m_decl": "0x0D80000000000003", "m_value": data.Object{"$": "STUConfigVarArray", "m_configVars": data.List{
			data.Object{"$": "STUConfigVarEntityReference", "m_placeable": 77}, schemaInt(34),
		}}},
	}
	values := SchemaValues(entries, nil, scripttest.Names(), func(index int) expr.Value { return expr.Entity{ID: uint32(index + 100)} })
	want := []VarValue{
		{Scope: expr.EntityScope, ID: 1, Value: 12},
		{Scope: expr.EntityScope, ID: 2, Value: 0},
		{Scope: expr.EntityScope, ID: 3, Value: expr.Entity{ID: 177}},
	}
	if !slices.Equal(values, want) {
		t.Fatalf("entity schema = %#v, want %#v", values, want)
	}
}

func schemaArray(items ...int) data.Object {
	var configs data.List
	for _, n := range items {
		configs = append(configs, schemaInt(n))
	}
	return data.Object{"$": "STUConfigVarArray", "m_configVars": configs}
}

func schemaInt(n int) data.Object { return data.Object{"$": "STUConfigVarInt", "m_value": n} }
