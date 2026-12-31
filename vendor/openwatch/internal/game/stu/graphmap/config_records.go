// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"
	"sort"

	"openwatch/internal/game/stu"
)

// TypeMissionDefinition is decoded extension .10D, stored as GUID type 0x308.
// These records carry graph-with-overrides trees reached by placed mission
// loaders. Their graph references must enter the same closure as mode/body
// graphs, before model, animation and effect dependencies are collected.
const TypeMissionDefinition uint64 = 0x308

func (m *Mapper) configRecord(doc *stu.Doc) (Object, []int, []uint64) {
	record, _ := m.recordValue(doc).(Object)
	refs := m.refs(doc)
	var graphs []int
	for _, guid := range sortedUnique(refsOf(refs, TypeGraph)) {
		graphs = append(graphs, int(guid&guidIndexMask))
	}
	sort.Ints(graphs)
	return record, graphs, sortedUnique(refsOf(refs, TypeEntity))
}

func (m *Mapper) collectConfigRecords(src Source, res *Result, typ uint64) ([]int, []uint64) {
	var graphs []int
	var definitions []uint64
	for _, guid := range sortedUnique(src.OfType(typ)) {
		doc, err := m.decode(src, guid)
		if err != nil {
			res.Issues = append(res.Issues, fmt.Sprintf("graph configuration %016X: %v", guid, err))
			continue
		}
		record, roots, entities := m.configRecord(doc)
		if record != nil {
			res.Records[guidText(guid)] = record
		}
		graphs = append(graphs, roots...)
		definitions = append(definitions, entities...)
	}
	return graphs, definitions
}
