// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// GetIndexInArray walks m_array with the client's collection walk: a value that is not a list is the one
// element, nothing is no element. GetIndexInArray(true in 7) is 0 (test table STUConfigVarGetIndexInArray).
func TestAnIndexInAValueThatIsNoListIsItsOneItem(t *testing.T) {
	c := NewComponent(Config{Names: &expr.Names{}})
	inst := &Instance{Comp: c, ID: 1, Initialized: true}
	c.instances.set(1, inst)
	seven := map[string]any{"$": "STUConfigVarInt", "m_value": 7}
	yes := map[string]any{"$": "STUConfigVarBool", "m_value": 1}
	for _, tc := range []struct {
		name string
		cfg  expr.Config
		want expr.Value
	}{
		{"true in 7", expr.Config{"$": ClassIndexOf, "m_array": seven, "m_item": yes}, 0},
		{"3 in 7", expr.Config{"$": ClassIndexOf, "m_array": seven, "m_item": map[string]any{"$": "STUConfigVarInt", "m_value": 3}}, -1},
		{"true in absent", expr.Config{"$": ClassIndexOf, "m_item": yes}, -1},
	} {
		if got := IndexOf(tc.cfg, inst); !expr.Same(got, tc.want) {
			t.Errorf("%s: %#v, want %#v", tc.name, got, tc.want)
		}
	}
}

// GetMinArrayValue takes the least by `
// far, so min(1, NaN, -3) is -3 (test table STUConfigVarGetMinArrayValue, case nan).
func TestTheLeastOfAListSkipsANaN(t *testing.T) {
	c := NewComponent(Config{Names: &expr.Names{}})
	inst := &Instance{Comp: c, ID: 1, Initialized: true}
	c.instances.set(1, inst)
	float := func(v float64) map[string]any { return map[string]any{"$": "STUConfigVarFloat", "m_value": v} }
	list := map[string]any{"$": "STUConfigVarArray", "m_configVars": []any{float(1), float(math.NaN()), float(-3)}}
	if got := Least(expr.Config{"$": ClassLeast, "m_array": list}, inst); !expr.Same(got, -3.0) {
		t.Errorf("min(1, NaN, -3) = %#v, want -3", got)
	}
}

// An instance reads an Enumeration with a type and no id from the graph data's enumeration record: the first option's word
func TestAnEnumerationReadsItsTypesRecord(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {"0x0C8800000000001B": {"$": "STUEnumeration",
		"m_options": [{"$": "STUEnumerationOption", "m_id": "0x01C000000000630F"}, {"$": "STUEnumerationOption", "m_id": "0x01C0000000006885"}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := NewComponent(Config{Names: &expr.Names{}, Graphs: store})
	inst := &Instance{Comp: c, ID: 1, Initialized: true}
	c.instances.set(1, inst)
	cfg := map[string]any{"$": "STUConfigVarEnumeration", "m_type": "0x0C8800000000001B"}
	if got := inst.Evaluate(cfg, nil); got != (expr.Asset{GUID: 0x1B630F}) {
		t.Errorf("enumeration 0x1B without an id: %#v, want 0x1B630F", got)
	}
}
