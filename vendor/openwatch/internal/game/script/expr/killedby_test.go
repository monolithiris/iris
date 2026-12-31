// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: STUConfigVarGetKiller not asking the world for m_entity, or asking it for no entity (the lookup fails: no value).
func TestKilledByAsksTheWorldForTheEntity(t *testing.T) {
	c := &participantCtx{listVars: newVars(map[int]expr.Value{5: expr.Entity{ID: 0x202}})}
	cfg := expr.Config{"$": expr.KilledByClass, "m_entity": dynamic(5, 0)}
	if got := expr.Evaluate(cfg, c); got != (expr.Entity{ID: 9}) || c.entity != 0x202 {
		t.Fatalf("got %v, asked %08X", got, c.entity)
	}
	c.entity = 1
	if got := expr.Evaluate(expr.Config{"$": expr.KilledByClass}, c); got != nil || c.entity != 1 {
		t.Fatalf("no entity: got %v, asked %08X", got, c.entity)
	}
}
