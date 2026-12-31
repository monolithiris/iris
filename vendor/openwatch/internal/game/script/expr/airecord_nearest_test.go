// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: STUConfigVarGetClosestAITarget answering a value for an
// entity without component 70, anything but the invalid entity for a control without records, or a made-up entity where the
// control holds a record (the records' positions are unread: Native).
func TestAIRecordNearestWithoutRecords(t *testing.T) {
	nearest := func(controller uint32, ctx expr.Context) expr.Value {
		return expr.Evaluate(expr.Config{"$": expr.AIRecordNearestClass, "m_targeter": expr.Entity{ID: controller},
			"m_includeAllies": false}, ctx)
	}
	if v := nearest(0x900, emptyRecordCtx{newClassCtx()}); v != (expr.Entity{ID: expr.InvalidEntity}) {
		t.Errorf("a control without records answers %v, want the invalid entity", v)
	}
	if v := nearest(0x905, recordCtx{newClassCtx()}); v != nil {
		t.Errorf("an entity without component 70 answers %v, want no value", v)
	}
	if v := nearest(0x900, recordCtx{newClassCtx()}); v == (expr.Entity{ID: expr.InvalidEntity}) {
		t.Errorf("a control with a record answers the invalid entity, want the record's (Native) answer")
	}
}
