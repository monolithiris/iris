// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"reflect"
	"testing"

	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/schema"
)

// Configuration records can name graphs through deeply nested overrides. Keep
// the whole record and all of its graph/definition dependencies, not only the
// top-level script or the graph that first referred to the record.
func TestConfigRecordRetainsNestedGraphRoots(t *testing.T) {
	reg := &schema.Registry{Classes: []*schema.Class{
		{Hash: 1, Name: "Config", Fields: []schema.Field{{Hash: 11, Name: "script", Type: "STUConfigVar", Reader: schema.Embedded}}},
		{Hash: 2, Name: "Script", Fields: []schema.Field{
			{Hash: 21, Name: "graph", Type: "teStructuredDataAssetRef<ulong>"},
			{Hash: 22, Name: "child", Type: "STUConfigVar", Reader: schema.Embedded},
			{Hash: 23, Name: "definition", Type: "teStructuredDataAssetRef<ulong>"},
		}},
	}}
	reg.Index()
	rootClass, _ := reg.ByHash(1)
	scriptClass, _ := reg.ByHash(2)
	child := &stu.Instance{Class: scriptClass, Hash: 2, Fields: map[uint32]any{
		21: stu.AssetRef{GUID: 0x0580000000000322},
		23: stu.AssetRef{GUID: 0x0400000000000123},
	}}
	script := &stu.Instance{Class: scriptClass, Hash: 2, Fields: map[uint32]any{
		21: stu.AssetRef{GUID: 0x0580000000000321}, 22: child,
	}}
	doc := &stu.Doc{Instances: []*stu.Instance{{Class: rootClass, Hash: 1, Fields: map[uint32]any{11: script}}}}
	record, graphs, definitions := NewMapper(reg).configRecord(doc)
	if record["$"] != "Config" || record["script"].(Object)["child"].(Object)["graph"] != "0x0580000000000322" {
		t.Fatalf("nested configuration lost: %v", record)
	}
	if !reflect.DeepEqual(graphs, []int{0x321, 0x322}) || !reflect.DeepEqual(definitions, []uint64{0x0400000000000123}) {
		t.Fatalf("dependency roots: graphs %X, definitions %X", graphs, definitions)
	}
}
