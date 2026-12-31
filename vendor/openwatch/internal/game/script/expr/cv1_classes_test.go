// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"fmt"
	"strings"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// logged is a fresh class context whose warnings are collected.
func logged() (*classCtx, *[]string) {
	var lines []string
	c := newClassCtx()
	c.W = &expr.Warner{Log: func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }}
	return c, &lines
}

// Catches: a controller miss handed on to the native fallback,
// which logged it as a server gap ("not computed on the server") although stock answers nothing there too (census cv1: 902
// lines from made entities and bots).
func TestControllerMissIsQuiet(t *testing.T) {
	t.Parallel()
	c, lines := logged()
	ctx := missCtx{c}
	for _, entity := range []int{5, 0xA0040000, 0xC0001000} {
		if v := expr.Evaluate(expr.Config{"$": expr.ControllerClass, stuname.M_controlledEntity: entity}, ctx); v != nil {
			t.Errorf("F7262B36(%#x) on a miss = %#v; want no value", entity, v)
		}
	}
	if len(*lines) != 0 {
		t.Errorf("a controller miss logged %q", *lines)
	}
}

// Catches: STUConfigVarGetDynamicConfigValue left to Native (null, "not computed"). Stock: its reference resets
// the out value to its type's default and never reads m_dynamicConfig; the mode graph 0x0CBB reads it as a number and a condition.
func TestClassA753DC79IsTheZeroDefault(t *testing.T) {
	t.Parallel()
	for _, key := range []int{1826790315, 266461246, 0} {
		c, lines := logged()
		cfg := expr.Config{"$": stuname.STUConfigVarGetDynamicConfigValue, stuname.M_dynamicConfig: key}
		if got := expr.Evaluate(cfg, c); got != expr.F32(0) {
			t.Errorf("A753DC79 (key %d) = %#v; want 0", key, got)
		}
		if expr.Truthy(expr.Evaluate(cfg, c)) {
			t.Errorf("A753DC79 (key %d) holds as a condition", key)
		}
		if len(*lines) != 0 && strings.Contains(strings.Join(*lines, "\n"), "A753DC79") {
			t.Errorf("A753DC79 logged %q", *lines)
		}
	}
}

// Catches: STUConfigVarGet2DDistance left to Native ("not computed", census cv2: map object graph 0x0BC1 n12). zeroes both
// points' y and answers the root of (0 + dx*dx) + dz*dz, the zero vector for an absent point.
func TestClass0816083AIsTheDistanceAcrossTheGround(t *testing.T) {
	t.Parallel()
	c, lines := logged()
	cfg := expr.Config{"$": stuname.STUConfigVarGet2DDistance,
		stuname.M_posA: expr.Config{"$": "STUConfigVarVec3", "m_value": expr.Config{"x": 1.0, "y": 50.0, "z": 1.0}},
		stuname.M_posB: expr.Config{"$": "STUConfigVarVec3", "m_value": expr.Config{"x": 4.0, "y": -7.0, "z": 5.0}}}
	if got := expr.Evaluate(cfg, c); got != expr.F32(5) {
		t.Errorf("0816083A = %#v; want 5 (y ignored)", got)
	}
	if got := expr.Evaluate(expr.Config{"$": stuname.STUConfigVarGet2DDistance}, c); got != expr.F32(0) {
		t.Errorf("0816083A of two absent points = %#v; want 0", got)
	}
	if len(*lines) != 0 {
		t.Errorf("0816083A logged %q", *lines)
	}
}

// Catches: STUConfigVarIsCustomGame left to Native (null, "not computed on the server" at the mode graph 0x0F4A n547). The client has
// no impl record for it, so the server answers; false gives n547's stack B182C5C9() as every reachable branch does.
func TestClass21A5BB52IsFalse(t *testing.T) {
	t.Parallel()
	c, lines := logged()
	if got := expr.Evaluate(expr.Config{"$": "STUConfigVarIsCustomGame"}, c); got != false {
		t.Errorf("21A5BB52 = %#v; want false", got)
	}
	if len(*lines) != 0 {
		t.Errorf("21A5BB52 logged %q", *lines)
	}
}
