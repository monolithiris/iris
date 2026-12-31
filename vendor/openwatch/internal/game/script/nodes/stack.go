// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func registerStack(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &stackState{Base: runtime.Base{State: s}} },
		"STUStatescriptStateStack", stuname.STUStatescriptStateStackAnimParam)
}

// stackState is OnBegin: push an entry {state, priority} on m_out_Var. The last entry is the top: its
// state follows m_topSubgraphPlug, every other m_underSubgraphPlug (only on a change). The variable reads the top's
// m_value. The entry is popped at the end.
type stackState struct {
	runtime.Base
	top, under bool
	reading    bool // OutputRead is evaluating m_value
	value      expr.Value
	v          *runtime.Var
	// valueField is the node's m_value, read once per node (the graph data does not change): a dependency's change reads it twice
	valueNode    *graph.Node
	valueField   any
	valueReading expr.Reading    // valueField's
	recheck      runtime.Recheck // the last evaluation of m_value's reads
	// moved says an evaluation since the last push (OutputRead's) read an answer other than the one before it
	moved bool
}

func (st *stackState) valueExpression() any {
	if st.valueNode != st.Node {
		st.valueNode, st.valueField = st.Node, st.Field("m_value")
		st.valueReading = expr.ReadingOf(st.valueField)
	}
	return st.valueField
}

// entryValue is the entry's m_value. An expression that reads the stack's own variable (a weapon's slowdown:
// #23184 * 0.4) sees what the variable holds below this entry, and the state never watches its own variable: its
// own write would change the value it just read, forever (unverified reading: the client stops an instance after
// 1000 events at one time, which this loop reached).
func (st *stackState) entryValue() expr.Value {
	expression := st.valueExpression()
	if expression == nil {
		return nil
	}
	if st.v == nil {
		return st.EvaluateReadingRef(expression, st.valueReading, true)
	}
	saved := st.v.WithoutLinksOf(st.State)
	defer func() {
		st.v.Links = saved
		st.v.Unwatch(st.State)
	}()
	return st.EvaluateReadingRef(expression, st.valueReading, true)
}

// recheckedValue is entryValue, evaluated again only when a read of the last evaluation answers otherwise (runtime.Recheck):
// the entry holds that evaluation's value. The reads are asked again as the evaluation asks them, with the entry taken off.
func (st *stackState) recheckedValue() (expr.Value, bool) {
	expression := st.valueExpression()
	if expression == nil {
		return nil, false
	}
	if st.v != nil {
		saved := st.v.WithoutLinksOf(st.State)
		defer func() {
			st.v.Links = saved
			st.v.Unwatch(st.State)
		}()
	}
	if st.recheck.Same(st.State) {
		return st.value, true
	}
	var value expr.Value
	st.recheck.Record(st.State, func() { value = st.EvaluateReadingRef(expression, st.valueReading, true) })
	return value, false
}

func (st *stackState) OnBegin() {
	st.recheck.Forget()
	st.top, st.under = false, false
	target, ok := expr.Lvalue(st.Field("m_out_Var"))
	st.v = nil
	if ok {
		st.v = st.Inst.FindVar(target.Scope, target.ID, true)
	}
	st.value = st.entryValue()
	if !ok {
		return
	}
	priority := st.StackPriority(st.Field("m_priority"))
	st.Link(target, 0, priority.Level, priority.Above, true)
}

func (st *stackState) StackChanged(v *runtime.Var) {
	if !st.Active || st.Ending || v != st.v || len(v.Links) == 0 {
		return
	}
	if v.Links[len(v.Links)-1].State == st.State {
		if !st.top {
			st.top, st.under = true, false
			st.Inst.ExitSubgraph(st.Node, "m_underSubgraphPlug")
			st.Inst.Follow(st.Node, "m_topSubgraphPlug", st.State)
		}
	} else if !st.under {
		st.top, st.under = false, true
		st.Inst.ExitSubgraph(st.Node, "m_topSubgraphPlug")
		st.Inst.Follow(st.Node, "m_underSubgraphPlug", st.State)
	}
}

func (st *stackState) DependencyChanged() {
	if st.v == nil || st.valueExpression() == nil {
		return
	}
	// Stock slot 25 has no value compare: a dependency other than the stack's own variable (never watched, see
	// entryValue) pushes the entry again, and with an unchanged link runs: every watcher
	// of the variable re-evaluates, whether its value changed or not.
	st.push(false)
}

// PollChanged is the poll (Base.Tick) of an entry whose m_value read an answer of the world that is no variable. In the client
// the read subscribes the state to the answer's slot in its entity's table of 92, and the
// game wakes a slot's states on its own event, never at a tick; the stack's dependency node then
// pushes with no value compare (DependencyChanged). The server has no such events, so the poll stands for them: the entry is
// pushed when a read answers otherwise since the last push, whether its value changed or not. A record that cannot be asked
// again (runtime.Recheck) is never the same: it pushes at every poll.
func (st *stackState) PollChanged() {
	if st.v == nil || st.valueExpression() == nil {
		return
	}
	st.push(true)
}

func (st *stackState) push(poll bool) {
	before := st.v.Value()
	value, same := st.recheckedValue()
	if poll && same && !st.moved {
		return
	}
	st.value, st.moved = value, false
	st.Inst.Comp.StackMoved(st.v, before)
}

func (st *stackState) OnEnd(finished bool) {
	st.recheck.Forget()
	st.Inst.ExitSubgraph(st.Node, "m_topSubgraphPlug")
	st.Inst.ExitSubgraph(st.Node, "m_underSubgraphPlug")
	if st.v != nil {
		v := st.v
		st.v = nil
		st.Unlink(v, false)
	}
	st.top, st.under = false, false
}

func (st *stackState) Output(slot int) expr.Value { return st.value }

// OutputRead is a graph's read of the variable: the client answers it with the entry's m_value evaluated now, not the one
// pushed at the last dependency change. MEASURED (scanprobe at TrackTargets' scan, Brigitte_primary 20261114-025706
// and -031022): Brigitte's flail angle #7092 (0x1248 Stack n109/n113, -15 + 30 * #154^2) read the chase #154 of that same
// read, with neither the chase nor the Stack on the instance's tick lists (+0x238, +0x250); the cached value lagged one frame
// and the server's sweep hit one scan after the client's (hit list #375 rows).
func (st *stackState) OutputRead(int) {
	if st.Active && !st.Ending && !st.reading && st.valueExpression() != nil {
		st.reading = true // a value that reads back through another stack to this one answers the cache
		value, same := st.recheckedValue()
		st.value, st.moved = value, st.moved || !same
		st.reading = false
	}
}

// stackItems are the four payload lists of a stack entry, by top and under: a snapshot only reads one (as booleanSwitch's).
var stackItems = [2][2][]runtime.PayloadItem{
	{{{Name: "top", Value: false}, {Name: "under", Value: false}}, {{Name: "top", Value: false}, {Name: "under", Value: true}}},
	{{{Name: "top", Value: true}, {Name: "under", Value: false}}, {{Name: "top", Value: true}, {Name: "under", Value: true}}},
}

func (st *stackState) PayloadItems() []runtime.PayloadItem {
	return stackItems[b2i(st.top)][b2i(st.under)]
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (st *stackState) Payload() runtime.Payload {
	return runtime.Payload{"top": st.top, "under": st.under}
}
