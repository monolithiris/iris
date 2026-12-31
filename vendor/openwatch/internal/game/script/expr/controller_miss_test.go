// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// missCtx (missctx_test.go) asks and knows controllers, but has no entry for any entity.

// Catches: a controller lookup miss answered as the entity itself (STUConfigVarGetEntityController) or the graph's owner (STUConfigVarGetLocalPlayer).
// leaves a miss of unanswered; gives the null id.
func TestControllerMissIsUnansweredAndLocalControllerMissIsNull(t *testing.T) {
	ctx := missCtx{newClassCtx()}
	f7 := expr.Config{"$": expr.ControllerClass, stuname.M_controlledEntity: 5}
	if v := expr.Evaluate(f7, ctx); v != nil {
		t.Errorf("F7262B36 on a miss = %#v; want no value", v)
	}
	if got := expr.Evaluate(expr.Config{"$": stuname.STUConfigVarGetLocalPlayer}, ctx); got != (expr.Entity{}) {
		t.Errorf("8985E00A on a miss = %#v; want the null id", got)
	}
}
