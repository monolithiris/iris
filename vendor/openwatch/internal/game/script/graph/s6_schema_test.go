// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// A definition's statescript schema (m_initialGlobalValues) sets entity variables, which the client's component start writes with
// once it made the graphs: the AI definitions 0x1958, 0x1959 and 0x1DD3 set 0x1A55 to 1.0, 0.85 and 1.0.
// Catches: graphmap's body record dropping the schema, so the server's entity starts with 0x1A55 unset where the client's holds it.
// Oracle: the install's definitions, as the client's ow-formats placeable::schema_entity_values reads them.
func TestADefinitionsSchemaSetsItsEntityVariables(t *testing.T) {
	t.Parallel()
	s := gamedatatest.Graphs(t)
	for def, want := range map[uint64]float64{guidname.EntityJunkensteinAI1958: 1, guidname.EntityJunkensteinRoadhogAI: 0.85, guidname.EntityJunkensteinAI1DD3: 1} {
		d, ok := s.Definition(def)
		if !ok {
			t.Errorf("no definition %016X", def)
			continue
		}
		got := map[int]expr.Value{}
		for _, v := range runtime.SchemaValues(d.Schema, nil, nil, nil) {
			if v.Scope != expr.EntityScope {
				t.Errorf("%016X: variable %X is set in scope %d, not the entity's", def, v.ID, v.Scope)
			}
			got[v.ID] = v.Value
		}
		f := expr.ToFloat(got[0x1A55], -1)
		if f < want-1e-6 || f > want+1e-6 {
			t.Errorf("%016X sets 0x1A55 to %v, want %v (schema %v)", def, got[0x1A55], want, d.Schema)
		}
	}
}

// A placeable's statescript instance data has a schema of its own (+0x28), which the client's writes after the
// definition's: on Havana's archives (map 0xAFE) placeable 1750 (definition 0x2B55) sets 0x32F6 to an entity reference, placeable
// 118 of the same chunk, and 0x2328 to one whose uuid names no entity of the chunk, which gives nothing: the int 0.
// Catches: the placeable reader leaving the instance data's schema out, or its references unresolved.
// Oracle: the install's entity chunk of map 0xAFE (the client's ow-formats EntityPlaceable::entity_values and
// Machine::write_entity_overrides). Map 0x6FE's 91/93/95/97 (0x24B4) are statics of definition 0x16DC, which runs no graph.
func TestAPlaceablesSchemaSetsItsEntityVariables(t *testing.T) {
	t.Parallel()
	s := gamedatatest.Graphs(t)
	const mapGUID = guidname.MapHavanaStormRising
	for _, p := range s.Placed(mapGUID) {
		if p.Index != 1750 {
			continue
		}
		got := map[int]expr.Value{}
		for _, v := range runtime.SchemaValues(s.SchemaOf(p), nil, scripttest.Names(), func(i int) expr.Value { return expr.Entity{ID: 0x80000000 | uint32(i)} }) {
			got[v.ID] = v.Value
		}
		if want := (expr.Entity{ID: 0x80000000 | 118}); got[0x32F6] != want {
			t.Errorf("placeable 1750 sets 0x32F6 to %v, want %v (schema %v)", got[0x32F6], want, p.Schema)
		}
		if got[0x2328] != 0 {
			t.Errorf("placeable 1750 sets 0x2328 to %v, want the int 0 (its reference names no entity of the chunk)", got[0x2328])
		}
		return
	}
	t.Fatalf("map %X places no entity 1750 that runs graphs", uint64(mapGUID))
}
