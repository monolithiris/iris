// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// recordCtx is a class context whose controller 0x900 holds a record of the target 0x901 only.
type recordCtx struct{ *classCtx }

func (recordCtx) AIRecord(controller, target uint32) (bool, bool) {
	if controller != 0x900 {
		return false, false
	}
	return target == 0x901 || target == 0, true
}

// Catches: STUConfigVarAITargetNotVisibleTime and STUConfigVarAITargetVisibleTime answering anything but their no-record branch for a
// target the control holds no record of, a value for an entity without component 70, or a
// made-up float for a held record (the records' writer is not in the client: Native). The data's instances name their
// fields m_target and m_perceiver.
func TestAIRecordFloatsAnswerTheNoRecordBranch(t *testing.T) {
	store := scripttest.Graphs(t)
	seen := 0
	for _, idx := range store.Indexes() {
		g := store.Graph(idx)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil {
				continue
			}
			walkConfigs(map[string]any(n.Fields), func(o map[string]any) {
				if o["$"] != expr.AIRecordFloatClass && o["$"] != expr.AIRecordFloat2Class {
					return
				}
				seen++
				for _, k := range []string{"m_perceiver", "m_target"} {
					if _, ok := o[k]; !ok {
						t.Fatalf("graph %X: %v without %s: %v", idx, o["$"], k, o)
					}
				}
			})
		}
	}
	if seen == 0 {
		t.Skip("no graph uses the classes")
	}
	ask := func(class string, owner, target uint32) expr.Value {
		cfg := expr.Config{"$": class, "m_perceiver": expr.Entity{ID: owner}, "m_target": expr.Entity{ID: target}}
		return expr.Evaluate(cfg, recordCtx{newClassCtx()})
	}
	if v := ask(expr.AIRecordFloatClass, 0x900, 0x902); v != float64(math.MaxFloat32) {
		t.Errorf("44A67DA2 of a target without a record = %v, want FLT_MAX", v)
	}
	if v := ask(expr.AIRecordFloat2Class, 0x900, 0x902); v != nil {
		t.Errorf("571A427A of a target without a record = %v, want no value", v)
	}
	for _, class := range []string{expr.AIRecordFloatClass, expr.AIRecordFloat2Class} {
		if v := ask(class, 0x905, 0x901); v != nil {
			t.Errorf("%s of an entity without component 70 = %v, want no value", class, v)
		}
		if v := ask(class, 0x900, 0); class == expr.AIRecordFloatClass && v != float64(math.MaxFloat32) {
			t.Errorf("%s of no target = %v, want the no-record answer", class, v)
		}
		if v := ask(class, 0x900, 0x901); v == float64(math.MaxFloat32) {
			t.Errorf("%s of a held record = FLT_MAX, want the record's (Native) answer", class)
		}
	}
}

// Catches: STUConfigVarIsLowViolenceModeEnabled answering
// anything but false or leaving a use unanswered: the server has no local player's options and its lobby forces none.
func TestLowViolenceIsFalse(t *testing.T) {
	store := scripttest.Graphs(t)
	seen := 0
	for _, idx := range store.Indexes() {
		g := store.Graph(idx)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil {
				continue
			}
			walkConfigs(map[string]any(n.Fields), func(o map[string]any) {
				if o["$"] != expr.LowViolenceClass {
					return
				}
				seen++
				if v := expr.Evaluate(expr.Config(o), newClassCtx()); v != false {
					t.Fatalf("graph %X: %v, want false", idx, v)
				}
			})
		}
	}
	if seen == 0 {
		t.Skip("no graph uses STUConfigVarIsLowViolenceModeEnabled")
	}
}

// Catches: STUConfigVarGetNumVisibleAITargets counting anything for a control without records, a value for an entity
// without component 70, or a made-up count where the control holds a record (its fields are unread: Native). The data's
// instances name the controller m_targeter.
func TestAIRecordCountIsZeroWithoutRecords(t *testing.T) {
	store := scripttest.Graphs(t)
	seen := 0
	for _, idx := range store.Indexes() {
		g := store.Graph(idx)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil {
				continue
			}
			walkConfigs(map[string]any(n.Fields), func(o map[string]any) {
				if o["$"] != expr.AIRecordCountClass {
					return
				}
				seen++
				if _, ok := o["m_targeter"]; !ok {
					t.Fatalf("graph %X: STUConfigVarGetNumVisibleAITargets without m_targeter: %v", idx, o)
				}
			})
		}
	}
	if seen == 0 {
		t.Skip("no graph uses STUConfigVarGetNumVisibleAITargets")
	}
	count := func(controller uint32, ctx expr.Context) expr.Value {
		return expr.Evaluate(expr.Config{"$": expr.AIRecordCountClass, "m_targeter": expr.Entity{ID: controller},
			"m_optWithinRange": 5.0}, ctx)
	}
	if v := count(0x900, emptyRecordCtx{newClassCtx()}); v != 0 {
		t.Errorf("a control without records counts %v, want 0", v)
	}
	if v := count(0x905, recordCtx{newClassCtx()}); v != nil {
		t.Errorf("an entity without component 70 counts %v, want no value", v)
	}
	if v := count(0x900, recordCtx{newClassCtx()}); v == 0 {
		t.Errorf("a control with a record counts 0, want the record's (Native) answer")
	}
}

// emptyRecordCtx is a class context whose controller 0x900 holds no record.
type emptyRecordCtx struct{ *classCtx }

func (emptyRecordCtx) AIRecord(controller, target uint32) (bool, bool) {
	return false, controller == 0x900
}

// Catches: STUConfigVarInMatchmaking answering anything but false:
// the server is no queuing client.
func TestInQueueIsFalse(t *testing.T) {
	if v := expr.Evaluate(expr.Config{"$": expr.InQueueClass}, newClassCtx()); v != false {
		t.Fatalf("STUConfigVarInMatchmaking = %v, want false", v)
	}
}

// Catches: STUConfigVarIsUsingColorblindTeamColor answering a value: the server is no
// game client, and answers nothing without one.
func TestMaterialTierHasNoValueOnTheServer(t *testing.T) {
	if v := expr.Evaluate(expr.Config{"$": expr.MaterialTierClass}, newClassCtx()); v != nil {
		t.Fatalf("STUConfigVarIsUsingColorblindTeamColor = %v, want no value", v)
	}
}

// Catches: STUConfigVarGetGlobalEntity answering anything but the null entity: with no
// game client writes the null id and succeeds.
func TestLocalClientEntityIsTheNullEntity(t *testing.T) {
	if v := expr.Evaluate(expr.Config{"$": expr.LocalClientEntityClass}, newClassCtx()); v != (expr.Entity{}) {
		t.Fatalf("STUConfigVarGetGlobalEntity = %v, want the null entity", v)
	}
}
