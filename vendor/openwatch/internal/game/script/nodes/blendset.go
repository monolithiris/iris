// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func registerBlendSet(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &applyBlendSet{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateSetOverrideAnimBlendTreeSet)
}

// applyBlendSet is ApplyBlendSet: while on, the blend tree set
// m_overrideAnimBlendTreeSet is in slot m_level of the body's animation component, where an Anim state's alias is
// looked up (animLength).
type applyBlendSet struct {
	runtime.Base
	slot     int
	set, was uint64
	on       bool
}

func (a *applyBlendSet) OnBegin() {
	level := data.Int(a.Field("m_level"))
	if level < 0 || level > 3 {
		return
	}
	if level == 0 {
		level = 2
	}
	set := uint64(0)
	if cfg := a.Field(stuname.M_overrideAnimBlendTreeSet); cfg != nil {
		set = literalGUID(a.State, cfg, "m_blendTreeSet")
	}
	if set == 0 {
		return
	}
	comp := a.Inst.Comp
	a.slot, a.set, a.was, a.on = level, set, comp.AnimSets[level], true
	comp.AnimSets[level] = set
}

func (a *applyBlendSet) OnEnd(bool) {
	if !a.on {
		return
	}
	a.on = false
	if comp := a.Inst.Comp; comp.AnimSets[a.slot] == a.set {
		comp.AnimSets[a.slot] = a.was
	}
}
