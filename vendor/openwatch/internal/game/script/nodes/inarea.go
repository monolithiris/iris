// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// AreaWorld is a world that knows the areas of its entities and who stands in them.
type AreaWorld interface {
	// InArea reports whether the entity stands in the area of the entity area; known is false when the world lacks either.
	InArea(entity, area uint32) (in, known bool)
}

func registerInArea(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &inArea{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateTrackCharacterMoverInArea)
}

// inArea is STUStatescriptStateTrackCharacterMoverInArea, a server-only state of the control point's aura 0xF00: while it is on,
// m_out_IsInArea says whether the body with the aura (m_characterMoverEntity, the owner) stands in the area of the aura's
// applier (m_areaEntity, the point). The client only subscribes: its enter 0xd2bef0 finds a component of the applier by id and
// puts a handle with the owner's id on that component's list (0xd37ef0, 0xd0f140), and its update is the base's. The test takes
// the applier's oriented Area boxes against the owner's place, at a height over the feet the world picks (HYPOTHESIS: the
// middle of the body, the C++ server's rule; refuted by a recording in which a body counts with its feet at the box's edge).
type inArea struct {
	runtime.Base
	last, wrote bool // the last value this activation wrote, and whether it wrote one
}

func (a *inArea) OnBegin() {
	a.wrote = false
	a.Ticks()
	a.refresh()
}

func (a *inArea) Tick() { a.refresh() }

func (a *inArea) OnEnd(finished bool) { a.write(false) }

func (a *inArea) refresh() {
	world, ok := a.Inst.Comp.World.(AreaWorld)
	if !ok {
		return
	}
	in, known := world.InArea(expr.ToEntity(a.EvalField(stuname.M_characterMoverEntity, true)), expr.ToEntity(a.EvalField(stuname.M_areaEntity, true)))
	a.write(known && in)
}

// write puts the answer in m_out_IsInArea when it is not the one this activation wrote last.
func (a *inArea) write(in bool) {
	if a.wrote && a.last == in {
		return
	}
	target, ok := expr.Lvalue(a.Field(stuname.M_out_IsInArea))
	if !ok {
		return
	}
	a.last, a.wrote = in, true
	a.Inst.Write(target, true, in)
}
