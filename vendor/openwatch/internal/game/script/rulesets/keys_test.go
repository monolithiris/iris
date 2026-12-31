// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rulesets

import (
	"slices"
	"testing"
)

// Catches: a ruleset key the listener inventory (cmd/listeners) does not count as the server's (the body holds every ruleset
// key its graphs sync at the entity scope), so a switch over it (0xC90 n100 on 0x254C) reads as a wait nobody fills.
func TestKeysListsEveryKeyOfEverySchemaOnce(t *testing.T) {
	t.Parallel()
	table, err := Parse([]byte(`{"schemas": {"0x1": {"0x254C": true, "0x254A": 3}, "0x2": {"0x254C": false, "0x2547": {"float": 1.5}}},
		"heroes": {}, "modes": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	keys := table.Keys()
	slices.Sort(keys)
	if want := []int{0x2547, 0x254A, 0x254C}; !slices.Equal(keys, want) {
		t.Fatalf("keys %x, want %x", keys, want)
	}
	if (*Table)(nil).Keys() != nil {
		t.Fatal("a nil table has keys")
	}
}
