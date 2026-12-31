// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// arrayKeyCounterClass is STUStatescriptStateArrayKeyCounter (no name in stuname: no code used it before).
const arrayKeyCounterClass = "STUStatescriptStateArrayKeyCounter"

func registerArrayKeyCounter(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &arrayKeyCounter{Base: runtime.Base{State: s}} }, arrayKeyCounterClass)
}

// arrayKeyCounter is ArrayKeyCounter, a server-only state (no client code to read): while it is on it adds 1 to the
// entry of m_out_Array keyed by m_key, and takes it off when it ends; an entry that falls to 0 goes. Its one use is The
// Car Wash's 0x0BD9 (the application script of aura 0x026E, which each Sentry Turret beam puts on its target): n2 counts
// the applications in force per sender (#40, param 0x09 = the hero responsible) in the target's global #7738, n3 reads
// #7738e[#40] >= 3 right after the begin. The meaning is INFERRED from the name and that graph: a counter shared by the
// instances of one entity only means something when each application runs its own instance (runtime.Component.ApplyAura).
type arrayKeyCounter struct {
	runtime.Base
	target  expr.VarRef
	key     expr.Value
	counted bool
}

func (a *arrayKeyCounter) OnEnter() {
	a.counted = false
	target, ok := expr.Lvalue(a.Field(stuname.M_out_Array))
	if !ok {
		return
	}
	key := a.Inst.EvalFieldOf(a.Node.Class, a.Node.Fields, "m_key", nil, false)
	if !keySet(key) {
		return
	}
	a.target, a.key, a.counted = target, key, true
	a.add(1)
}

func (a *arrayKeyCounter) OnEnd(finished bool) {
	if a.counted {
		a.counted = false
		a.add(-1)
	}
}

// add moves the key's entry by d.
func (a *arrayKeyCounter) add(d int) {
	var items []expr.MapItem
	if held, ok := a.Inst.FindVar(a.target.Scope, a.target.ID, true).Value().(expr.Map); ok {
		items = slices.Clone(held.Items)
	}
	at := slices.IndexFunc(items, func(item expr.MapItem) bool { return keySet(item.Key) && expr.Equal(item.Key, a.key) })
	n := d
	if at >= 0 {
		n += int(expr.ToFloat(items[at].Value, 0))
	}
	switch {
	case at >= 0 && n <= 0:
		items = slices.Delete(items, at, at+1)
	case at >= 0:
		items[at].Value = n
	case n > 0:
		items = append(items, expr.MapItem{Key: a.key, Value: n})
	}
	a.Inst.Write(a.target, true, expr.Map{Items: items})
}
