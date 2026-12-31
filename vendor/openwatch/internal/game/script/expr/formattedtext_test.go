// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches: STUConfigVarFormatString leaving a format that gives no string unanswered; stock answers the empty string
// . A plain string format stays the text itself, and every graph instance answers.
func TestFormattedTextUnsetFormatIsTheEmptyString(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		cfg  expr.Config
		want expr.Value
	}{
		{expr.Config{"$": expr.FormattedTextClass}, ""},
		{expr.Config{"$": expr.FormattedTextClass, stuname.M_formatSpecifier: map[string]any{"$": stuname.STUConfigVarBacklitColor}}, ""},
	} {
		if got := expr.Evaluate(tc.cfg, newClassCtx()); got != tc.want {
			t.Errorf("%v: %#v, want %#v", tc.cfg, got, tc.want)
		}
	}
	for _, cfg := range instancesOf(t, expr.FormattedTextClass) {
		if expr.Evaluate(cfg, newClassCtx()) == nil {
			t.Fatalf("instance %v: unanswered", cfg)
		}
	}
}
