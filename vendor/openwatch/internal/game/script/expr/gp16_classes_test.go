// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// The local-client classes on a server, for every instance the graphs carry. Catches: STUConfigVarIsEntityPossessedByLiveGameLocalPlayer answering anything but
// false (: no local player Bool(false)) and STUConfigVarBacklitColor answering a
// value or warning "not computed".
func TestLocalClientClassesOnAServer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		class string
		want  expr.Value
	}{{stuname.STUConfigVarIsEntityPossessedByLiveGameLocalPlayer, false}, {stuname.STUConfigVarBacklitColor, nil}} {
		cfgs := instancesOf(t, tc.class)
		if len(cfgs) == 0 {
			t.Fatalf("no %s instance", tc.class)
		}
		for _, cfg := range cfgs {
			ctx := newClassCtx()
			var lines []string
			ctx.W.Log = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
			if got := expr.Evaluate(cfg, ctx); got != tc.want {
				t.Fatalf("%s: %#v, want %#v", tc.class, got, tc.want)
			}
			if len(lines) != 0 {
				t.Fatalf("%s warned: %v", tc.class, lines)
			}
		}
	}
}

// Catches: STUConfigVarStringTime printing other than one decimal place under 10 s with the flag set (string
// 0x0DE000000000456F "|Rfn %1$s:F1;"), other than the integer cut toward zero at 10 s and over or with the flag clear,
// or other than the defaults (time 0.0, flag true) for unset fields; and any graph instance giving no string.
func TestTimeTextAsStock(t *testing.T) {
	t.Parallel()
	f := func(v float64) map[string]any { return map[string]any{"$": "STUConfigVarFloat", "m_value": v} }
	b := func(v bool) map[string]any { return map[string]any{"$": "STUConfigVarBool", "m_value": v} }
	for _, tc := range []struct {
		cfg  expr.Config
		want string
	}{
		{expr.Config{"$": expr.TimeTextClass}, "0.0"},
		{expr.Config{"$": expr.TimeTextClass, stuname.M_time: f(3.25)}, "3.3"},
		{expr.Config{"$": expr.TimeTextClass, stuname.M_time: f(9.94)}, "9.9"},
		{expr.Config{"$": expr.TimeTextClass, stuname.M_time: f(10)}, "10"},
		{expr.Config{"$": expr.TimeTextClass, stuname.M_time: f(42.9)}, "42"},
		{expr.Config{"$": expr.TimeTextClass, stuname.M_time: f(3.25), stuname.M_useLessThan10sCountDown: b(false)}, "3"},
		{expr.Config{"$": expr.TimeTextClass, stuname.M_time: f(-1.5)}, "-1.5"},
	} {
		if got := expr.Evaluate(tc.cfg, newClassCtx()); got != tc.want {
			t.Errorf("%v: %#v, want %q", tc.cfg, got, tc.want)
		}
	}
	for _, cfg := range instancesOf(t, expr.TimeTextClass) {
		if _, ok := expr.Evaluate(cfg, newClassCtx()).(string); !ok {
			t.Fatalf("instance %v: no string", cfg)
		}
	}
}
