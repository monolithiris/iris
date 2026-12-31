// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: STUConfigVarIsPartyLeader not answering true on a server, and
// STUConfigVarGetEntityGameModeParticipantPossessable giving anything but the null id for an unset entity.
func TestMayTrainAndControlledBodyOfNoEntity(t *testing.T) {
	t.Parallel()
	if got := expr.Evaluate(expr.Config{"$": "STUConfigVarIsPartyLeader"}, newClassCtx()); got != true { // the front-end graphs are not held
		t.Fatalf("STUConfigVarIsPartyLeader: %#v, want true", got)
	}
	if got := expr.Evaluate(expr.Config{"$": expr.ControlledBodyClass}, newClassCtx()); got != nil && got != (expr.Entity{}) {
		t.Fatalf("STUConfigVarGetEntityGameModeParticipantPossessable of no entity: %#v, want the null id", got)
	}
}

// The view classes on a server, where no local player plays. Catches: STUConfigVarIsEntityViewedFirstPerson answering anything but false (stock
// : the view cast of ctx vt+0x70 is null, then Bool(false)), and STUConfigVarGetLocalPlayerPrimaryPossessable /
// STUConfigVarGetCosmeticEntity answering a value or warning "not computed" (: no local player at ctx vt+0x40
// return false with no value, /), STUConfigVarGetLocalPlayer1PEntity the same, and STUConfigVarIsCurrentInstanceOfType false.
func TestViewClassesOnAServerWithNoLocalPlayer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		class string
		want  expr.Value
	}{{"STUConfigVarIsEntityViewedFirstPerson", false}, {"STUConfigVarGetLocalPlayerPrimaryPossessable", nil}, {"STUConfigVarGetCosmeticEntity", nil}, {"STUConfigVarGetLocalPlayer1PEntity", nil}, {"STUConfigVarIsCurrentInstanceOfType", false}} {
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

// Catches: STUConfigVarIsFromReelKillCam / STUConfigVarIsFromReelHighlight answering anything but false on the server (: a world that is not the replay world
// writes false) and STUConfigVarGetHealthPvEProgressionScalar answering a value or warning (no runtime record: the base evaluator
// fails, so no value), STUConfigVarGetHeroLoadoutIcon the reference 0, and STUConfigVarGetAIDifficultyGUID the same (its parent STUConfigVarResource has no record either).
func TestReplayAndWrapperClassesOnTheServer(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		class string
		want  expr.Value
	}{{"STUConfigVarIsFromReelKillCam", false}, {"STUConfigVarIsFromReelHighlight", false}, {expr.EntityWrapperClass, nil}, {expr.ResourceEntityClass, nil}, {"STUConfigVarGetHeroLoadoutIcon", expr.Asset{}}, {"STUConfigVarGetScoreStat", nil}, {"STUConfigVarGetNumSeenBy", nil}} {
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

// Catches: STUConfigVarVec3Comp other than (m_valueX, m_valueY, m_valueZ) as numbers (a bool 1 or 0, an int
// as a float), 0 for a missing field, or no value.
func TestThreeNumberVector(t *testing.T) {
	t.Parallel()
	f := func(v float64) map[string]any { return map[string]any{"$": "STUConfigVarFloat", "m_value": v} }
	b := func(v bool) map[string]any { return map[string]any{"$": "STUConfigVarBool", "m_value": v} }
	for _, tc := range []struct {
		cfg  expr.Config
		want expr.Value
	}{
		{expr.Config{"$": "STUConfigVarVec3Comp"}, expr.Vec3{}},
		{expr.Config{"$": "STUConfigVarVec3Comp", "m_valueX": f(2.5), "m_valueY": f(0.1), "m_valueZ": f(-4)}, expr.Vec3{X: 2.5, Y: expr.F32(0.1), Z: -4}},
		{expr.Config{"$": "STUConfigVarVec3Comp", "m_valueY": b(true)}, expr.Vec3{Y: 1}},
	} {
		if got := expr.Evaluate(tc.cfg, newClassCtx()); got != tc.want {
			t.Errorf("%v: %#v, want %#v", tc.cfg, got, tc.want)
		}
	}
}

// Catches: a class whose evaluator is answering other than false.
func TestFalseEvaluatorClasses(t *testing.T) {
	t.Parallel()
	for _, class := range expr.FalseEvaluatorClasses {
		if got := expr.Evaluate(expr.Config{"$": class}, newClassCtx()); got != false {
			t.Errorf("%s: %#v, want false", class, got)
		}
	}
}

// Catches: a class whose evaluator is answering a value.
func TestNoValueEvaluatorClasses(t *testing.T) {
	t.Parallel()
	for _, class := range expr.NoValueEvaluatorClasses {
		if got := expr.Evaluate(expr.Config{"$": class}, newClassCtx()); got != nil {
			t.Errorf("%s: %#v, want no value", class, got)
		}
	}
}

// Catches: a class with no runtime record (NoRecordClasses) answering a value.
func TestNoRecordClasses(t *testing.T) {
	t.Parallel()
	for _, class := range expr.NoRecordClasses {
		if got := expr.Evaluate(expr.Config{"$": class}, newClassCtx()); got != nil {
			t.Errorf("%s: %#v, want no value", class, got)
		}
	}
}
