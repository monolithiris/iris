// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

func registerViewLock(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &viewLock{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateLimitAim)
}

// viewLock is the view lock STUStatescriptStateLimitAim as the statescript sees it; the match holds the view in its limits
// (match.kitView.lock). Its begin links the variable m_out_BaseYawInDegreesWS (config +0x118) to the state at output slot 0
// ; the DLL read the link live (cvr i=0 id=2013 n=1 e20=0, vt
// , run 20261103-182105-p110_pingrb3). Its output is (+0x204 + +0x1EC) * 57.29578: the view clamp
// sets +0x1EC to m_baseYawInDegrees (config +0x100) times 0.017453292 (again each frame unless m_behavior,
// +0x120, says to read it once) and +0x204 to 0, which only a based entity's yaw changes. So the
// variable reads the lock's yaw in degrees through a float32 round trip (Doomfist's punch: #501 -90 -> C2B40000, as the DLL
// read it). The end bakes that output into the variable's base and lets the link go ((state, 0, 0)).
type viewLock struct {
	runtime.Base
	v   *runtime.Var
	yaw expr.Value // read at the begin when m_behavior is set
}

func (l *viewLock) OnBegin() {
	l.v, l.yaw = nil, nil
	if data.Truthy(l.Node.Fields[stuname.M_behavior]) {
		l.yaw = l.lockYaw()
	}
	if target, ok := expr.Lvalue(l.Field(stuname.M_out_BaseYawInDegreesWS)); ok {
		l.v = l.Link(target, 0, 0, true, false)
	}
}

func (l *viewLock) lockYaw() expr.Value {
	deg := 0.0
	if cfg := l.Field(stuname.M_baseYawInDegrees); cfg != nil {
		deg = expr.Float(l.Evaluate(cfg, false))
	}
	radians := expr.F32(deg * float64(float32(0.017453292)))
	return expr.F32(radians * float64(float32(57.29578)))
}

func (l *viewLock) OnEnd(finished bool) {
	if l.v != nil {
		v := l.v
		l.v = nil
		l.Unlink(v, true)
	}
}

func (l *viewLock) Output(slot int) expr.Value {
	if l.yaw != nil {
		return l.yaw
	}
	return l.lockYaw()
}
