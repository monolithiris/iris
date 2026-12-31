// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// PlacedSchema evaluates shared component values before its graphs start.
// UUID references were resolved by the map reader to placeable indexes. Unlike
// graph schema overrides, every value belongs to the entity's shared scope.
func PlacedSchema(entries data.List, first int, names *expr.Names) []runtime.VarValue {
	var values []runtime.VarValue
	ctx := expr.BaseContext{R: expr.NewRand(1), N: names}
	for _, item := range entries {
		entry := data.Obj(item)
		id := int(data.GUID(entry["m_decl"]) & 0xFFFF)
		configuration := data.Obj(entry["m_value"])
		var value expr.Value
		if configuration["$"] == "STUConfigVarEntityReference" {
			index, known := configuration["m_placeable"]
			if !known {
				continue
			}
			value = expr.Entity{ID: 0x80000000 | uint32(data.Int(index)+first)}
		} else {
			value = expr.Evaluate(configuration, ctx)
		}
		if id == 0 || value == nil {
			continue
		}
		replaced := false
		for i := range values {
			if values[i].ID == id {
				values[i].Value, replaced = value, true
				break
			}
		}
		if !replaced {
			values = append(values, runtime.VarValue{Scope: expr.EntityScope, ID: id, Value: value})
		}
	}
	return values
}
