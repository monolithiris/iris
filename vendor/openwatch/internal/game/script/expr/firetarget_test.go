// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

type fireTargetCtx struct{ *classCtx }

func (fireTargetCtx) FireTarget(uint32, int) (uint32, bool) { return 0, false }

// Catches: STUConfigVarGetAITarget giving no entity for a slot the context knows nothing of; stock hands vt+0x238 the
// null entity as the default and always writes an entity.
func TestFireTargetUnknownIsTheNullEntity(t *testing.T) {
	t.Parallel()
	for _, cfg := range instancesOf(t, expr.FireTargetClass) {
		if got := expr.Evaluate(cfg, fireTargetCtx{newClassCtx()}); got != (expr.Entity{}) {
			t.Fatalf("instance %v: %#v, want the null entity", cfg, got)
		}
	}
}
