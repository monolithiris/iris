// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The for-each state STUStatescriptStateForEachValue ("For each item" in scriptedit): its plug m_doByProxyPlug begins, once for each element of the list
// m_array, the states it links to, each element in a variable scope of its own (runtime.CreateScope) that holds the element in
// m_out_Value and its index in m_out_Index; a read one level up (parent 1) reaches the instance's variables (
// game/modes/game-mode-and-controller.md: the end-of-match body reads the step's variables as parent1.var). The client's class
// is ported in ow-formats statescript/nodes/foreach.rs; this is the same model.
//
// HYPOTHESES (the client port's): an element that stays when the list changes keeps its scope and what its plug began (matched
// by equality, the first unused match); one that leaves has its scope destroyed (its states end, what they made goes); every
// scope goes at the state's end; m_out_Index gets the element's index (never set in the data seen). Refuted by a client
// recording where a kept element's states begin again when the list changes.
type forEach struct {
	runtime.Base
	held []elementScope
}

// elementScope is an element of the list and the scope it was begun in.
type elementScope struct {
	element expr.Value
	scope   *runtime.Instance
}

func registerForEach(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &forEach{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateForEachValue)
}

func (f *forEach) OnBegin() {
	f.held = nil
	f.refresh()
}

func (f *forEach) DependencyChanged() {
	if f.Active {
		f.refresh()
	}
}

func (f *forEach) OnEnd(finished bool) {
	held := f.held
	f.held = nil
	for _, e := range held {
		e.release()
	}
}

// items are the elements the list holds now (listItems).
func (f *forEach) items() expr.Array { return listItems(f.EvalFieldRef(stuname.M_array, true)) }

// listItems are the elements of a for-each list as the client's slot 56 collects them from m_array (+0x108): of a
// list (type 0xc) every entry but the unset ones, else the single value; nothing is
// none.
func listItems(v expr.Value) expr.Array {
	switch v := v.(type) {
	case expr.Array:
		var out expr.Array
		for _, item := range v {
			if item != nil {
				out = append(out, item)
			}
		}
		return out
	case nil:
		return nil
	default:
		return expr.Array{v}
	}
}

// refresh keeps the scopes of the elements that stay, destroys the ones whose element left and begins a scope for each new
// element, in the list's order.
func (f *forEach) refresh() {
	now := f.items()
	used := make([]bool, len(f.held))
	kept := make([]int, len(now)) // the held scope each element keeps, -1 for a new one
	for i, item := range now {
		kept[i] = -1
		for j, e := range f.held {
			if !used[j] && expr.Equal(e.element, item) {
				used[j], kept[i] = true, j
				break
			}
		}
	}
	for j, e := range f.held {
		if !used[j] {
			e.release()
		}
	}
	old := f.held
	f.held = make([]elementScope, 0, len(now))
	for i, item := range now {
		if kept[i] >= 0 {
			f.held = append(f.held, old[kept[i]])
			continue
		}
		scope, err := f.Inst.Comp.CreateScope(f.Inst, f.Index)
		if err != nil {
			f.Inst.Warn(f.Node).Once("foreach"+err.Error(), "for-each: %v", err)
			return
		}
		f.held = append(f.held, elementScope{element: item, scope: scope})
		if target, ok := expr.Lvalue(f.Field(stuname.M_out_Value)); ok {
			scope.Write(target, true, item)
		}
		if target, ok := expr.Lvalue(f.Field(stuname.M_out_Index)); ok {
			scope.Write(target, true, len(f.held)-1)
		}
		scope.Follow(f.Node, stuname.M_doByProxyPlug, nil)
		if !f.Active {
			return
		}
	}
}

// release destroys the element's scope when it is still there.
func (e elementScope) release() {
	if e.scope.Held() {
		e.scope.Comp.Destroy(e.scope)
	}
}
