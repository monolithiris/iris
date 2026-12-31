// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"slices"
	"testing"
)

// Catches (issue 697): an entity that only a client default names left out of the collection.
func TestNamedEntitiesReadsEveryDefinitionOfARecord(t *testing.T) {
	got := namedEntities(Object{
		"m_entityDef": "0x0400000000000033",
		"list":        []any{Object{"m_child": "0x040000000000015B"}, "0x0580000000000023", "text", 4.0, nil},
	})
	slices.Sort(got)
	if want := []uint64{0x0400000000000033, 0x040000000000015B}; !slices.Equal(got, want) {
		t.Fatalf("named %X, want %X", got, want)
	}
}
