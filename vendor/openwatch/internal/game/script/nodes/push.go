// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"

	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// pushClass is STUStatescriptStateThrottleInDirection, scriptedit "Push": its begin runs the base begin and puts the
// state at the head of its component's update list; its update (slot 15,
// ) and its end (base end, off the list) run, which sums the states on the list (mover.PushSum:
// m_direction +0xE8, strength m_magnitude +0xF0, keep m_addToExistingThrottle +0xF8) and stamps the sum for the next frame on the
// movement component, where / turn it into the frame's throttles (mover.pushedThrottles).
const pushClass = stuname.STUStatescriptStateThrottleInDirection

// InputPushWorld is a world whose body's controls the Push states push; false: the world has no mover for the entity.
type InputPushWorld interface {
	PushInput(entity uint32, push mover.InputPush) bool
}

func registerPush(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &pushState{Base: runtime.Base{State: s}} }, pushClass)
}

type pushState struct{ runtime.Base }

func (p *pushState) OnBegin() {
	comp := p.Inst.Comp
	comp.InputPushes = append([]*runtime.State{p.State}, comp.InputPushes...)
	p.Ticks()
	p.update()
}

func (p *pushState) Tick() { p.update() }

func (p *pushState) OnEnd(bool) {
	comp := p.Inst.Comp
	if i := slices.Index(comp.InputPushes, p.State); i >= 0 {
		comp.InputPushes = slices.Delete(comp.InputPushes, i, i+1)
	}
	p.update() // the end runs the sum too: with none left it stamps a zero push without keep
}

// update is for the component of the state.
func (p *pushState) update() {
	comp := p.Inst.Comp
	world, ok := comp.World.(InputPushWorld)
	if !ok {
		return
	}
	var dirs [][3]float64
	var strengths []float64
	var keeps []bool
	for _, s := range comp.InputPushes {
		d, _ := configVector(s.Inst, s.Field("m_direction"), 0)
		dirs = append(dirs, d)
		strengths = append(strengths, configNumber(s.Inst, s.Field(stuname.M_magnitude), 0))
		keep := s.Field(stuname.M_addToExistingThrottle)
		keeps = append(keeps, keep != nil && expr.Truthy(s.Inst.Evaluate(keep, s)))
	}
	sum, keep := mover.PushSum(dirs, strengths, keeps)
	world.PushInput(comp.Entity, mover.InputPush{Frame: comp.Frame + 1, Vec: sum, Keep: keep})
}
