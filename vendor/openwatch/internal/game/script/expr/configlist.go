// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import "openwatch/internal/game/script/data"

// configList materializes the client's list iterator (PC 626E979E0, 626EA03D0,
// 626E9F700). Nested source lists and array values are flattened in order.
// Missing/null sources add nothing; null entries already inside an array keep
// their places. An empty list is an array, not an absent value.
func configList(cfg Config, ctx Context) Array {
	sources := data.Lst(cfg["m_configVars"])
	items := make(Array, 0, len(sources)) // most sources give one item each
	for _, source := range sources {
		if value := EvaluateRef(source, ctx); value != nil {
			items = appendFlat(items, value)
		}
	}
	return items
}

// appendFlat appends a value to items, an array's items one by one in order (nested arrays flattened): a function, not a
// closure made for every list.
func appendFlat(items Array, value Value) Array {
	if list, ok := value.(Array); ok {
		for _, item := range list {
			items = appendFlat(items, item)
		}
		return items
	}
	return append(items, value)
}
