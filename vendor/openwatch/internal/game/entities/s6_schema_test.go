// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// A made entity starts with the entity variables its definition's statescript schema (m_initialGlobalValues, graph.Body.Schema) sets: the
// client's component start writes them with once it made the graphs, a later entry over an earlier one, and an
// entry whose value gives nothing as the int 0 (the definitions 0x1958/0x1959/0x1DD3 of the install set 0x1A55 so, graph's
// TestADefinitionsSchemaSetsItsEntityVariables).
// Catches: the made entity's graphs reading the variable unset where the client's read the schema's value.
// Oracle: the client's ow-script entity_values_of / Machine::write_entity_overrides.
func TestAMadeEntityHoldsItsDefinitionsSchemaVariables(t *testing.T) {
	t.Parallel()
	const def = guidname.EntityJunkensteinRoadhogAI
	own := `{"index": 7, "states": [0], "entries": [1], "nodes": [` + node(0, "0", "STUStatescriptState", "") + `,` +
		node(1, "null", "STUStatescriptEntry", `, "m_outPlug": `+plug(`[0, "m_beginPlug"]`)) + `]}`
	schema := `[` + schemaEntry(0x1A55, 0.85) + `, {"m_decl": "0x0D8000000000002A", "m_value": {"$": "STUConfigVarEntityReference"}}]`
	overrides := `[{"m_decl":"0x0D8000000000002B","m_value":{"$":"STUConfigVarArray","m_configVars":[
		{"$":"STUConfigVarInt","m_value":12},{"$":"STUConfigVarInt","m_value":34}]}}]`
	text := `{"graphs": [` + own + `], "bodies": {}, "entities": {` + fmt.Sprintf(`"0x%016X": `, uint64(def)) +
		`{"graphs": [{"graph": 7, "m_overrides": ` + overrides + `}], "schema": ` + schema + `, "manager": null, "weapons": [], "components": ["STUStatescriptComponent"], "children": []}}}`
	store, err := graph.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	set := entities.New(entities.Config{Graphs: store, Names: scripttest.Names(), Registry: nodes.New(),
		Host: &host{stopped: map[*runtime.Component]bool{}, health: map[uint32][3]float64{}}}, 0)
	id, ok := set.MakeEntity(nodes.Making{Maker: body, Definition: def})
	if !ok {
		t.Fatal("the definition was not made")
	}
	comp := set.Get(id).Component()
	if comp == nil {
		t.Fatal("the entity has no statescript")
	}
	if v := comp.EntityVar(0x1A55, false); v == nil || expr.ToFloat(v.Value(), -1) != float64(float32(0.85)) {
		t.Errorf("the entity's 0x1A55 is %v, want 0.85", v)
	}
	if v := comp.EntityVar(0x2A, false); v == nil || v.Value() != 0 {
		t.Errorf("the entity's 0x2A is %v, want the int 0 (a reference that names nothing)", v)
	}
	if v := comp.Instance(1).FindVar(expr.InstanceScope, 0x2B, false); v == nil || !expr.Same(v.Value(), expr.Array{12, 34}) {
		t.Errorf("the graph's override 0x2B is %v, want [12 34]", v)
	}
}
