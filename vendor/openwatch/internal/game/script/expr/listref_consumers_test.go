// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: STUConfigVarArraySort reading its key as a value (slot 4: the first item of a list key) so a key list (Deathmatch 0x105D n12's
// (-score, 0x4964)) ranks by its first entry only. Every key here shares the first entry; the second (the candidate) orders them.
func TestSortedByKeyRanksAListKeyEntryByEntry(t *testing.T) {
	t.Parallel()
	c := newClassCtx()
	cand := dynamic(scripttest.Names().FilterCandidate(), 0)
	cfg := expr.Config{"$": stuname.STUConfigVarArraySort, stuname.M_array: configList(3, 1, 2), stuname.M_valueRank: configList(0, cand)}
	if got, want := expr.EvaluateRef(cfg, c), (expr.Array{1, 2, 3}); !reflect.DeepEqual(got, want) {
		t.Fatalf("sorted = %#v, want %#v", got, want)
	}
}

// Catches: STUConfigVarFindEntity handing the tag index only the first tag of a list member. hands each member to the tag
// collector, which walks every item, then asks.
func TestEntityOfTagAsksWithEveryTagOfAListMember(t *testing.T) {
	t.Parallel()
	anyF, _, _ := scripttest.Names().FindEntityFields()
	c := &tagCtx{classCtx: newClassCtx(), knows: true, known: true, first: 42}
	cfg := expr.Config{"$": expr.EntityOfTagClass, anyF: configList(uint64(11), uint64(12))}
	if got := expr.Evaluate(cfg, c); got != (expr.Entity{ID: 42}) {
		t.Fatalf("entity = %v, want 42", got)
	}
	if want := []uint64{11, 12}; !reflect.DeepEqual(c.any, want) {
		t.Fatalf("asked with any-of %v, want %v", c.any, want)
	}
}
