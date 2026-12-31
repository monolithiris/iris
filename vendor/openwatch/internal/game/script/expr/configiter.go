// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import "openwatch/internal/game/script/data"

// iteratorLists are the config-var list classes of base STUConfigVarIterable whose items come from their own iterator step (
// slots 7/8/9; slot 7 is the default, which zeroes the index and calls slot 8). The client's list walker
// takes such an iterator's item as it is: an item that is itself a list stays one item (only a plain list's
// elements are flattened, the tag 0xC test), and the walk ends when the step returns false.
var iteratorLists = []string{"STUConfigVarArrayDeep", "STUConfigVarEnumerationArray", "STUConfigVarColorArray", "STUConfigVarFloatArray", "STUConfigVarIntArray"}

// iteratorList is the whole list (slot 5) of an iterator list class over its m_configVars (m_configVars, +0x10):
// - STUConfigVarArrayDeep, step: one item for each child, its reference (vt+0x28); a null child or one with no
// reference gives Int 0, and the walk goes on to the end of the array.
// - STUConfigVarEnumerationArray, STUConfigVarColorArray, STUConfigVarFloatArray, STUConfigVarIntArray, step: each child's value (vt+0x20,
// slot 4); the walk ends at the first null child or the first child that has no value.
func iteratorList(class string, cfg Config, ctx Context) Array {
	items := Array{}
	var last Value = I32(0)
	for _, child := range data.Lst(cfg["m_configVars"]) {
		if class == "STUConfigVarArrayDeep" {
			// a null child repeats the element before it: the iterator's value is not reset (test table
			// STUConfigVarArrayDeep, case withnull: [5, null, 2] is [5, 5, 2])
			if child != nil {
				last = EvaluateRef(child, ctx)
				if last == nil {
					last = I32(0)
				}
			}
			items = append(items, last)
			continue
		}
		if child == nil {
			break
		}
		v := Evaluate(child, ctx)
		if v == nil {
			break
		}
		items = append(items, v)
	}
	return items
}
