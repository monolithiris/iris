// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

func TestBodyGraphKeepsItsArrayOverrideWhole(t *testing.T) {
	body := &BodyScript{Comp: runtime.NewComponent(runtime.Config{Names: scripttest.Names()})}
	item := graph.BodyGraph{Graph: 1, Overrides: data.List{
		data.Object{"m_decl": "0x0D80000000000001", "m_value": data.Object{"$": "STUConfigVarInt", "m_value": 1}},
		data.Object{"m_decl": "0x0D80000000000001", "m_value": data.Object{"$": "STUConfigVarArray", "m_configVars": data.List{
			data.Object{"$": "STUConfigVarInt", "m_value": 12},
			data.Object{"$": "STUConfigVarInt", "m_value": 34},
		}}},
	}}
	values := body.graphOverrides(item)
	if len(values) != 1 || values[0].ID != 1 || !expr.Same(values[0].Value, expr.Array{12, 34}) {
		t.Errorf("body graph overrides = %#v, want #1 = [12 34]", values)
	}
}
