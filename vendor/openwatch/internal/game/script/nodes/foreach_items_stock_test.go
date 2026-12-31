// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches a for-each giving an unset list entry a scope of its own: the client's slot 56 skips entries of type 0xff
// and takes a single value as a list of one.
func TestAForEachSkipsTheUnsetEntriesOfItsList(t *testing.T) {
	t.Parallel()
	if got := listItems(expr.Array{1, nil, 3}); len(got) != 2 || expr.Int(got[0]) != 1 || expr.Int(got[1]) != 3 {
		t.Fatalf("for-each items of [1 nil 3]: %v, want [1 3]", got)
	}
	if got := listItems(7); len(got) != 1 || expr.Int(got[0]) != 7 {
		t.Fatalf("for-each items of 7: %v, want [7]", got)
	}
	if got := listItems(nil); len(got) != 0 {
		t.Fatalf("for-each items of nothing: %v, want none", got)
	}
}
