// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches: an entity fact with its entity field unset handed to Native in a world that does not ask (map object graph 0x265F
// n7 reads STUConfigVarGetEntityFacingVector with no m_entity), logged as "not computed on the server" although looks
// the null id up, fails and answers nothing in every world (census cv1/cv3: 365 lines). The null-id answers that stock gives
// (the team -1, the pool getters 0) hold there too; a set field stays with Native.
func TestUnsetEntityFactIsTheNullIdAnswerInAWorldThatDoesNotAsk(t *testing.T) {
	t.Parallel()
	c, lines := logged()
	if v := expr.Evaluate(expr.Config{"$": stuname.STUConfigVarGetEntityFacingVector}, c); v != nil {
		t.Errorf("2200A66D with no m_entity = %#v; want no value", v)
	}
	if v := expr.Evaluate(expr.Config{"$": expr.TeamClass}, c); v != -1 {
		t.Errorf("team with no m_target = %#v; want -1", v)
	}
	if v := expr.Evaluate(expr.Config{"$": stuname.STUConfigVarGetEntityHealth}, c); v != 0.0 {
		t.Errorf("783B4CF0 with no m_entity = %#v; want 0", v)
	}
	if len(*lines) != 0 {
		t.Errorf("an unset entity field logged %q", *lines)
	}
	c2, lines2 := logged()
	expr.Evaluate(expr.Config{"$": stuname.STUConfigVarGetEntityFacingVector, "m_entity": expr.Config{"$": "STUConfigVarEntity", "m_value": 5}}, c2)
	if len(*lines2) == 0 {
		t.Errorf("2200A66D of a set entity in a world that does not ask was answered without Native")
	}
}
