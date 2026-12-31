// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gamedata_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
)

// The graph data keeps the enumeration records (114): graph 0xB7C n108 holds an Enumeration of the type 0x0C8800000000001B and
// no id, which the client reads as the type's first option. That type's first option is the
// identifier ...630F (DATA; the second decode's 114 folder agrees).
func TestTheGraphDataKeepsTheEnumerations(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	record, ok := store.Record(0x0C8800000000001B)
	if !ok || record.Class != graph.EnumerationRecord {
		t.Fatalf("enumeration 0x0C8800000000001B: %v %q, want an %s record", ok, record.Class, graph.EnumerationRecord)
	}
	first, ok := record.FirstOption()
	if !ok || first&0xFFFF != 0x630F {
		t.Fatalf("first option %016X %v, want the identifier ...630F", first, ok)
	}
	enumerations := 0
	for index := range uint64(0x1000) { // the enumerations' indices (0x009 .. 0x1xx in the data)
		if r, _ := store.Record(0x0C88000000000000 | index); r.Class == graph.EnumerationRecord && len(data.Lst(r.Fields["m_options"])) > 0 {
			enumerations++
		}
	}
	if enumerations < 100 {
		t.Fatalf("%d enumerations with options, want every one of the data's (191 assets)", enumerations)
	}
}
