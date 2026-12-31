// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"fmt"
	"slices"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func sprintf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

func registerConditions(r *runtime.Registry) {
	r.Handler(conditionBool, stuname.STUStatescriptCondition_Bool)
	r.Handler(contains, stuname.STUStatescriptCondition_ArrayContains)
	r.Handler(buttonHeld, stuname.STUStatescriptCondition_LogicalButton)
	r.Handler(elapsedCondition, stuname.STUStatescriptCondition_Timeout)
}

// branch is condition execute: a false result is taken when a false link is; a true one when a true
// link is, or when neither plug has links.
func branch(inst *runtime.Instance, node *graph.Node, caller *runtime.State, result bool) bool {
	if !result {
		return inst.Follow(node, "m_falsePlug", caller)
	}
	if inst.Follow(node, "m_truePlug", caller) {
		return true
	}
	return len(node.Links("m_truePlug")) == 0 && len(node.Links("m_falsePlug")) == 0
}

// conditionBool is Condition_Bool (evaluator 0x1B75DB0): m_condition read once, true or false. The condition actions
// (STUStatescriptCondition_Bool, STUStatescriptCondition_ArrayContains, STUStatescriptCondition_Timeout) share the execute 0x1B73CB0 and their evaluators only call the config var's
// eval and test the result: none links a state into the component's watcher list (0x1B70090 -> 0x1B94C30), which only
// states do in their begin (BooleanSwitch 0x1B98F50), re-reading their OWN condition on a change (slot 25). So an action
// condition run from a state's begin or other plug registers no watch for that state. On its transition path it does:
// there the follow hands the state on while it tries its transitions (State.TransitionWatcher).
func conditionBool(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	return branch(inst, node, caller, expr.Truthy(inst.EvalFieldOf(node.Class, node.Fields, "m_condition", caller.TransitionWatcher(), false)))
}

// contains: the container m_array has an element equal to m_value (eval 0x1B75A30); no watch, as conditionBool. The
// client gives false for no container (+0x98), for neither m_key (+0xA0, 2F709539) nor m_value (+0xA8, 07DD813E), and for a
// key or value that is unanswered (the config var's eval returns false); otherwise it walks the container with the iterator
// 0x1b7e940/0x1b7f680/0x1b7f700 comparing the entry's key (+0) with m_key and its value (+0x10) with m_value: both set
// need both equal (0x1b75b58 then 0x1b75b6a), one set needs that one (0x1b75c3b key, 0x1b75d19 value). The iterator yields
// a list's own {key, value} entries (0x1b7f8bd), a map's pairs (vt+0x38/+0x40 into it+0x80) and a scalar as {none, value}
// (it+0x90); here a Map holds the keyed entries and an Array's or scalar's entries carry no key (none never equals a key).
// No 1.74 instance sets m_key (fields.csv).
func contains(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	return branch(inst, node, caller, containsValue(inst, node, caller))
}

func containsValue(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	keyCfg, valueCfg := node.Fields["m_key"], node.Fields["m_value"]
	if node.Fields[stuname.M_array] == nil || (keyCfg == nil && valueCfg == nil) {
		return false
	}
	container := inst.EvalFieldOf(node.Class, node.Fields, stuname.M_array, caller.TransitionWatcher(), true)
	var key, value expr.Value
	if keyCfg != nil {
		if key = inst.EvalFieldOf(node.Class, node.Fields, "m_key", caller.TransitionWatcher(), false); key == nil {
			return false
		}
	}
	if valueCfg != nil {
		if value = inst.EvalFieldOf(node.Class, node.Fields, "m_value", caller.TransitionWatcher(), false); value == nil {
			return false
		}
	}
	var entries []expr.MapItem
	switch x := container.(type) {
	case expr.Map:
		entries = x.Items
	case expr.Array:
		for _, item := range x {
			entries = append(entries, expr.MapItem{Value: item})
		}
	case nil:
	default:
		entries = []expr.MapItem{{Value: container}}
	}
	return slices.ContainsFunc(entries, func(e expr.MapItem) bool {
		return (keyCfg == nil || (e.Key != nil && expr.Equal(e.Key, key))) && (valueCfg == nil || expr.Equal(e.Value, value))
	})
}

// buttonHeld is STUStatescriptCondition_LogicalButton, the logical-button condition (the client's evaluator 0x1B758C0, MEASURED from its code). It
// is false for a button that a DisableLogicalButton state holds off. For the button of the edge being handled (a press or a
// release) m_buttonGoingDown makes it true on a press and m_buttonComingUp on a release; then, on any call, m_buttonIsDown makes it true
// while the button is held and m_buttonIsUp while it is not. m_buttonGoingDown is 1 where the data names none (the class default),
// the others 0. Between edges (a timer, a variable) there is no current edge: only the held modes can hold. No
// m_logicalButton (+0xA8) is false; an unanswered one is button -1 (0xf65260 default -1), read with the caller as watcher.
func buttonHeld(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	return branch(inst, node, caller, buttonHeldValue(inst, node, caller))
}

func buttonHeldValue(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if node.Fields["m_logicalButton"] == nil {
		return false
	}
	button := -1
	if v := inst.EvalFieldOf(node.Class, node.Fields, "m_logicalButton", caller.TransitionWatcher(), false); v != nil {
		button = expr.Int(v)
	}
	comp := inst.Comp
	if len(comp.Disabled[button]) > 0 {
		return false
	}
	mode := func(field string, def bool) bool {
		v, ok := node.Fields[field]
		if !ok || v == nil {
			return def
		}
		return data.Truthy(v)
	}
	if comp.Button == button {
		if mode(stuname.M_buttonGoingDown, true) && comp.ButtonDown || mode(stuname.M_buttonComingUp, false) && !comp.ButtonDown {
			return true
		}
	}
	held := slices.Contains(comp.Held, button)
	return mode(stuname.M_buttonIsDown, false) && held || mode(stuname.M_buttonIsUp, false) && !held
}

// elapsedCondition is STUStatescriptCondition_Timeout (client evaluate 0x1B75730): true once m_timeoutSecs have passed since the
// caller began. The time passed is 0x1B71D10: now less the state's begin (0 before it), or less the instance's when no state
// calls. The seconds are read with the caller watching and made ms by secondsToMS (half away from zero); without the field, or
// with a negative time, the answer is false. Too early, the caller's timer events with parameter 0 are cancelled (0x1B703E0)
// and one is posted for the moment the time is up (0x1B71470); its dispatch tries the caller's transitions again (the Timer
// case of Instance.dispatchNow). With no
// caller nothing is posted. The event is NOT transient: it goes in the owner frame's event list like any timer of a
// networked state (CODE: 0x1B71470 allocates a type 1 event and never sets flag +0x28 bit 4; the owner event-list apply
// 0xA0BA30 sets aside only events with that bit or of a state whose +0xC0 byte is set (0x1B93670 via 0xA0FC80; +0xC0 =
// the node's m_clientOnly at +0x7A, copied at 0x1B914E0), frees every other event of the instance (0xA0AC30) and inserts
// the listed ones. A list without this timer drops the client's own re-check, and the transition fires late (dz8/dz9:
// Doomfist Seismic Slam's 0.48 s landing branch 1-2 frames late on the client, 0.2227 m per frame). An unanswered
// m_timeoutSecs is -1 seconds (0xf64c80 default -1.0 at 0x260fcc4), so false, not 0 seconds.
func elapsedCondition(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	cfg := node.Fields[stuname.M_timeoutSecs]
	if cfg == nil {
		return branch(inst, node, caller, false)
	}
	v := inst.Evaluate(cfg, caller.TransitionWatcher())
	if v == nil {
		return branch(inst, node, caller, false)
	}
	seconds := expr.ToFloat(v, -1)
	if !(seconds >= 0) { // a NaN is refused too
		return branch(inst, node, caller, false)
	}
	ms, now, begin := secondsToMS(seconds), inst.Comp.Now, inst.Start
	if caller != nil {
		begin = caller.Start
	}
	if now-begin >= ms {
		return branch(inst, node, caller, true)
	}
	if caller != nil {
		inst.CancelWhere(func(e *runtime.Event) bool {
			return e.State == caller && e.Kind == runtime.Timer && e.Param == 0
		})
		caller.TimerAt(begin+ms-now, 0, false)
	}
	return branch(inst, node, caller, false)
}
