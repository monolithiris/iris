// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/guidname"
	"slices"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// graphValue reads a graph reference or the evaluated STUConfigVarGraphWithOverrides representation:
// the graph under identifier 4065, followed by schema identifier/value pairs.
// The last entry for a key wins, as for a literal graph's schema overrides.
func graphValue(value expr.Value) (int, []runtime.VarValue, bool) {
	if reference, ok := value.(expr.Asset); ok {
		if validGraph(reference.GUID) {
			return int(reference.GUID & 0xFFFF), nil, true
		}
		return 0, nil, false
	}
	configuration, ok := value.(expr.Map)
	if !ok {
		return 0, nil, false
	}
	var guid uint64
	var schema []runtime.VarValue
	for _, pair := range configuration.Items {
		key, ok := pair.Key.(expr.Asset)
		if !ok {
			continue
		}
		if key.GUID == guidname.IdentifierGraphOverridesKey {
			if asset, ok := pair.Value.(expr.Asset); ok {
				guid = asset.GUID
			}
			continue
		}
		if key.GUID>>48 != 0x0D80 {
			continue
		}
		id := int(key.GUID & 0xFFFF)
		schema = slices.DeleteFunc(schema, func(v runtime.VarValue) bool { return v.ID == id })
		schema = append(schema, runtime.VarValue{Scope: expr.InstanceScope, ID: id, Value: pair.Value})
	}
	if !validGraph(guid) {
		return 0, nil, false
	}
	return int(guid & 0xFFFF), schema, true
}

func validGraph(guid uint64) bool {
	return guid>>48 == graph.GraphType && guid&0xFFFFFFFFFFFF != 0 && guid != ^uint64(0)
}
