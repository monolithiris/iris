// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/testutil"
)

// A map object starts with the entity variables its placement's schema sets (graph.Store.SchemaOf, the client's after
// the definition's), written before its graphs run: on Havana's archives (map 0xAFE) placeable 1750 holds 0x32F6, a
// reference to placeable 118 of the map, as soon as it is started.
// Catches: the schema read but not written, so the object's graphs read 0x32F6 unset where the client's hold the entity.
// Oracle: the install's entity chunk of map 0xAFE (the client's ow-script runtime write_entity_values).
func TestAMapObjectStartsWithItsPlacementsEntityVariables(t *testing.T) {
	t.Parallel()
	graphs := scripttest.Graphs(t)
	table, err := LoadTable(testutil.DataDir(t), graphs, scripttest.Names())
	if err != nil {
		t.Fatal(err)
	}
	const mapGUID = guidname.MapHavanaStormRising
	first, ok := graphs.FirstEntity(mapGUID)
	if !ok {
		t.Fatalf("map %X has no first entity", uint64(mapGUID))
	}
	for _, o := range table.set(mapGUID).objects {
		if o.Placeable != 1750+first {
			continue
		}
		r, err := Start(o, Config{Graphs: graphs, Names: scripttest.Names()})
		if err != nil {
			t.Fatal(err)
		}
		v := r.Comp.EntityVar(0x32F6, false)
		if v == nil {
			t.Fatalf("placeable 1750 starts without 0x32F6 (its entity variables %v)", o.EntityVars)
		}
		if want := (expr.Entity{ID: 0x80000000 | uint32(118+first)}); v.Value() != want {
			t.Fatalf("placeable 1750 starts with 0x32F6 = %v, want %v", v.Value(), want)
		}
		return
	}
	t.Fatalf("map %X has no object at placeable 1750", uint64(mapGUID))
}
