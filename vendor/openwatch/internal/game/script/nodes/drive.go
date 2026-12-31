// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Two states the client runs as plain states (their client classes override no behaviour of the base state's: their differ
// from it only in the first four slots, observed at runtime) and that only the server gives a meaning, seen by the clients in
// the body's movement records. Both are the tutorial's (the only uses in the install).
//
// - STUStatescriptStateAutoInput, the state of graph 0x9D1, whose one variable the identifier table names AutoInput (#0x177D): the body is driven
// as by the keys that string names while it is on. Every use hands it the string constant 0x2D2 with no text (the install's
// data, read with the STU reader: m_value absent): the body runs where its launcher's chain dashes it next (runahead.go);
// m_finishStateIfAllAutoInputEnds and m_finishAllAutoInputIfStateEnds (1 and 0) are handed on as the forward and sideways keys (INFERRED).
// - STUStatescriptStateAutoFacing, 0x956's state on its message 0x57F: while it is on the body faces the entity m_targetEntity names (the player the
// message's parameter 0x5C gives), its point m_targetOffset above the feet (INFERRED from its fields: an entity, a hard point and an
// offset of 1.6 m; the guide's steps send it once a blink is over and end it, 0x580, before the next turn).
//
// STUStatescriptStateAutoInput uses default begin/end and evaluates m_onFinishedPlug
// read of +0xf0, m_onFinishedPlug, through); m_finishAllAutoInputIfStateEnds (+0x100) and m_finishStateIfAllAutoInputEnds (+0x101) are one byte each, so the throttles
// are 0 or 1 (INFERRED: read as booleans). STUStatescriptStateAutoFacing, every slot the base default: the client gives it no
// behaviour; m_targetEntity +0xe8, m_targetOffset +0xf8 (the reading above stays INFERRED).
const (
	autoInputClass = "STUStatescriptStateAutoInput"
	faceClass      = "STUStatescriptStateAutoFacing"
)

// BodyDriver is a world whose body can be driven by held keys and turned to face an entity; each reports whether the world took it.
type BodyDriver interface {
	// RunToward gives the point the next held keys run the body toward, until it is within stop metres of it (runahead.go);
	// HoldInput holds the throttles (forward, right: -1 to 1) until ReleaseInput.
	RunToward(to expr.Vec3, stop float64)
	HoldInput(forward, right float64) bool
	ReleaseInput()
	// FaceEntity turns the body toward the entity's point offset above its feet until StopFacing.
	FaceEntity(entity uint32, offset expr.Vec3) bool
	StopFacing()
}

func registerDrive(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &autoInput{Base: runtime.Base{State: s}} }, autoInputClass)
	r.State(func(s *runtime.State) runtime.Hooks { return &faceEntity{Base: runtime.Base{State: s}} }, faceClass)
}

type autoInput struct {
	runtime.Base
	held bool
}

func (a *autoInput) OnBegin() {
	if driver, ok := a.Inst.Comp.World.(BodyDriver); ok {
		a.held = driver.HoldInput(data.Float(a.Field("m_finishStateIfAllAutoInputEnds")), data.Float(a.Field("m_finishAllAutoInputIfStateEnds")))
	}
}

func (a *autoInput) OnEnd(finished bool) {
	if driver, ok := a.Inst.Comp.World.(BodyDriver); ok && a.held {
		driver.ReleaseInput()
	}
	a.held = false
}

type faceEntity struct {
	runtime.Base
	facing bool
}

func (f *faceEntity) OnBegin() {
	driver, ok := f.Inst.Comp.World.(BodyDriver)
	if !ok {
		return
	}
	target := expr.ToEntity(f.EvalField("m_targetEntity", false))
	offset, _ := f.EvalField("m_targetOffset", false).(expr.Vec3)
	f.facing = expr.ValidEntity(target) && driver.FaceEntity(target, offset)
}

func (f *faceEntity) OnEnd(finished bool) {
	if driver, ok := f.Inst.Comp.World.(BodyDriver); ok && f.facing {
		driver.StopFacing()
	}
	f.facing = false
}
