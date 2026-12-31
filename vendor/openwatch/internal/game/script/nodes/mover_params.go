// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The link action STUStatescriptActionForcePathdataInvalidateEntity and the eye offset state STUStatescriptStateOverrideCharacterHeight, after commit c6a7e5c6
// (nodes/mover_params.go, driver/engine_state.go MoverLinkWorld and MoverParamWorld), read again in the 1.74 client.

// moverLink is STUStatescriptActionForcePathdataInvalidateEntity, a presentation class (presentation.BE90513A in the role table): the client's action adds m_entityID
// to the list of the graph entity's component 0x1C, whose job re-bakes the client's
// navigation grid round the listed entities. The server has no navigation grid and
// nothing of it is sent, so the action only follows m_outPlug.
func moverLink(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	return noOp(inst, node, caller)
}

// EyeOffsetWorld is a world whose body takes the offset STUStatescriptStateOverrideCharacterHeight gives its eye.
type EyeOffsetWorld interface {
	// SetEyeOffset sets the entity's offset (metres); false: the world has no body for the entity.
	SetEyeOffset(entity uint32, offset float64) bool
}

// eyeOffsetState is STUStatescriptStateOverrideCharacterHeight: its begin, its input-changed slot (+0xC8,
// ) and their helper find the entity m_target (+0xE8, the entity getter at +0x20) and write the float
// m_heightOffset into +0xD30 of its component; its end finds it again and
// writes 0. Each write replaces the last: the member is no stack. m_firstPersonHeightOffset (+0xF8, null in the data) is not read.
//
// CODE: the member is an offset of the body's eye height. Its one reader, the client's eye height, adds it
// to the first-person component's eye (+0x1C, or +0x20 under the movement state's crouch flag) and the state's spring offset
// (+0x2C) and scales the sum by the entity's scale; the eye point
// and the remote aim call it (mover.EyeHeight). The data's one use (graph 0x12F pos 167, m_target the graph's entity)
// gives it the instance variable 1165, which the graph chases between 0, -0.5 and -0.8 as the body changes configuration.
type eyeOffsetState struct {
	runtime.Base
	target uint32
}

func (m *eyeOffsetState) OnBegin() { m.give() }

func (m *eyeOffsetState) DependencyChanged() { m.give() }

func (m *eyeOffsetState) OnEnd(finished bool) {
	world, ok := m.Inst.Comp.World.(EyeOffsetWorld)
	if !ok {
		return
	}
	if target := m.targetOf(); target != 0 {
		world.SetEyeOffset(target, 0)
	}
	m.target = 0
}

func (m *eyeOffsetState) give() {
	world, ok := m.Inst.Comp.World.(EyeOffsetWorld)
	if !ok {
		return
	}
	target := m.targetOf()
	if target == 0 {
		return
	}
	offset := 0.0
	if cfg := m.Field(stuname.M_heightOffset); cfg != nil {
		offset = expr.F32(expr.Float(m.Evaluate(cfg, true)))
	}
	if world.SetEyeOffset(target, offset) {
		m.target = target
	}
}

// targetOf is the entity m_target names, the graph's own when the node names none; 0 when it names one that is not valid.
func (m *eyeOffsetState) targetOf() uint32 {
	cfg := m.Field("m_target")
	if cfg == nil {
		return m.Inst.Comp.Entity
	}
	if e := expr.ToEntity(m.Evaluate(cfg, false)); expr.ValidEntity(e) {
		return e
	}
	return 0
}

func registerMoverParams(r *runtime.Registry) {
	r.Handler(moverLink, stuname.STUStatescriptActionForcePathdataInvalidateEntity)
	r.State(func(s *runtime.State) runtime.Hooks { return &eyeOffsetState{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateOverrideCharacterHeight)
}
