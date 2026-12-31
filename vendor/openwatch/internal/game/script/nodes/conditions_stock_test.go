// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Catches the condition evaluators departing from the client on null and unanswered config vars: STUStatescriptCondition_Timeout reads an
// unanswered m_timeoutSecs as -1 seconds, so false, not 0 seconds (true at once);
// STUStatescriptCondition_LogicalButton is false without m_logicalButton and reads an unanswered one as button -1 (default
// -1), not button 0; STUStatescriptCondition_ArrayContains is false for an unanswered or missing m_value, not a match of a null element.
// With no links a condition handler returns its result.
func TestConditionsFollowTheClientOnUnansweredConfigVars(t *testing.T) {
	t.Parallel()
	const unset = 7102
	inst := arrayTestInstance(t)

	if elapsedCondition(inst, &graph.Node{Class: stuname.STUStatescriptCondition_Timeout, Fields: expr.Config{stuname.M_timeoutSecs: dynVar(unset)}}, nil) {
		t.Fatal(stuname.STUStatescriptCondition_Timeout + " with an unanswered " + stuname.M_timeoutSecs + " is true, want false (-1 seconds)")
	}
	if !elapsedCondition(inst, &graph.Node{Class: stuname.STUStatescriptCondition_Timeout, Fields: expr.Config{stuname.M_timeoutSecs: intLit(0)}}, nil) {
		t.Fatal(stuname.STUStatescriptCondition_Timeout + " with 0 seconds is false, want true")
	}

	inst.Comp.Held = []int{0}
	held := expr.Config{"m_logicalButton": dynVar(unset), stuname.M_buttonIsDown: true}
	if buttonHeld(inst, &graph.Node{Class: stuname.STUStatescriptCondition_LogicalButton, Fields: held}, nil) {
		t.Fatal(stuname.STUStatescriptCondition_LogicalButton + " with an unanswered button matched held button 0, want button -1 (not held)")
	}
	if buttonHeld(inst, &graph.Node{Class: stuname.STUStatescriptCondition_LogicalButton, Fields: expr.Config{stuname.M_buttonIsUp: true}}, nil) {
		t.Fatal(stuname.STUStatescriptCondition_LogicalButton + " without m_logicalButton is true, want false")
	}
	if !buttonHeld(inst, &graph.Node{Class: stuname.STUStatescriptCondition_LogicalButton, Fields: expr.Config{"m_logicalButton": intLit(0), stuname.M_buttonIsDown: true}}, nil) {
		t.Fatal(stuname.STUStatescriptCondition_LogicalButton + " for held button 0 is false, want true")
	}

	const list = 7103
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: list}, true, expr.Array{nil, 3})
	if contains(inst, &graph.Node{Class: stuname.STUStatescriptCondition_ArrayContains, Fields: expr.Config{stuname.M_array: dynVar(list), "m_value": dynVar(unset)}}, nil) {
		t.Fatal(stuname.STUStatescriptCondition_ArrayContains + " with an unanswered m_value matched a null element, want false")
	}
	if contains(inst, &graph.Node{Class: stuname.STUStatescriptCondition_ArrayContains, Fields: expr.Config{stuname.M_array: dynVar(list)}}, nil) {
		t.Fatal(stuname.STUStatescriptCondition_ArrayContains + " without m_value or m_key is true, want false")
	}
	if !contains(inst, &graph.Node{Class: stuname.STUStatescriptCondition_ArrayContains, Fields: expr.Config{stuname.M_array: dynVar(list), "m_value": intLit(3)}}, nil) {
		t.Fatal(stuname.STUStatescriptCondition_ArrayContains + " for an element in the list is false, want true")
	}
}

// Catches the elapsed condition keeping its re-check timer out of the owner frame's event list. The client posts it
// through (type 1, param 0, flag +0x28 bit 4 clear), and its owner event-list apply frees every event
// of a networked state that the list does not carry. A
// transient timer made the client lose its 0.48 s re-check in Doomfist's Seismic Slam (landing branch 1-2 frames late).
// A client-only caller's timer stays out of the list (the client keeps it itself).
func TestElapsedTimerIsInTheOwnerEventList(t *testing.T) {
	t.Parallel()
	inst := arrayTestInstance(t)
	node := &graph.Node{Class: stuname.STUStatescriptCondition_Timeout, Fields: expr.Config{stuname.M_timeoutSecs: expr.Config{"$": "STUConfigVarFloat", "m_value": 0.48}}}
	caller := &runtime.State{Inst: inst, Node: &graph.Node{Class: stuname.STUStatescriptStateMovementMod}, Index: 1, Start: inst.Comp.Now}
	if elapsedCondition(inst, node, caller) {
		t.Fatal("0.48 s condition true at the begin")
	}
	var at []int
	for e := range inst.Timers {
		if e.State == caller && e.Kind == runtime.Timer && e.Param == 0 {
			at = append(at, e.Time)
		}
	}
	if len(at) != 1 || at[0] != caller.Start+480 {
		t.Fatalf("owner event list timers of the caller = %v, want one at begin+480 (%d)", at, caller.Start+480)
	}
	local := &runtime.State{Inst: inst, Node: &graph.Node{Class: stuname.STUStatescriptStateMovementMod, ClientOnly: true}, Index: 2, Start: inst.Comp.Now}
	elapsedCondition(inst, node, local)
	for e := range inst.Timers {
		if e.State == local {
			t.Fatal("a client-only caller's timer is in the owner event list")
		}
	}
}
