// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// leapClass is STUStatescriptStateLaunchVelocity, scriptedit "Leap". Its begin links m_out_launchVel (+0x110) to output 0
// through the Stack push (slot 0, no priority, above, no stack flag) and the time object m_launchType (+0x108) to
// output 1 or 2 by its class (type = STULaunchVelocityType_Time, descriptor: its m_out_speed at +0x10, slot 1; type
// : slot 2); its end drops both links. Its output reads the vectors m_gravity (+0xE8),
// m_startPos (+0xF0), m_endPos (+0xF8), m_targetVelocity (+0x100) each time it is read.
const leapClass = stuname.STUStatescriptStateLaunchVelocity

// leapTimeClass is STULaunchVelocityType_Time, the time object whose flight time is its m_time.
const leapTimeClass = stuname.STULaunchVelocityType_Time

func registerLeap(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &leapState{Base: runtime.Base{State: s}} }, leapClass)
}

type leapState struct {
	runtime.Base
	linked []*runtime.Var
}

func (l *leapState) timeObject() (data.Object, bool) {
	o, ok := l.Field(stuname.M_launchType).(data.Object)
	return o, ok && data.Str(o["$"]) == leapTimeClass
}

func (l *leapState) OnBegin() {
	l.linked = l.linked[:0]
	if target, ok := expr.Lvalue(l.Field(stuname.M_out_launchVel)); ok {
		l.linked = append(l.linked, l.Link(target, 0, 0, true, false))
	}
	// The other time class is not modelled: no graph data names it.
	if o, ok := l.timeObject(); ok {
		if target, ok := expr.Lvalue(o[stuname.M_out_speed]); ok {
			l.linked = append(l.linked, l.Link(target, 1, 0, true, false))
		}
	}
}

func (l *leapState) OnEnd(bool) {
	for _, v := range l.linked {
		l.Unlink(v, false)
	}
	l.linked = l.linked[:0]
}

// Output is for the STULaunchVelocityType_Time time object: slot 0 the launch velocity, slot 1 its length.
func (l *leapState) Output(slot int) expr.Value {
	o, ok := l.timeObject()
	if !ok {
		return nil
	}
	gravity, _ := configVector(l.Inst, l.Field(stuname.M_gravity), 0)
	from, _ := configVector(l.Inst, l.Field(stuname.M_startPos), 0)
	to, _ := configVector(l.Inst, l.Field(stuname.M_endPos), 0)
	extra, _ := configVector(l.Inst, l.Field(stuname.M_targetVelocity), 0)
	vel, speed := leapLaunch(from, to, gravity, extra, configNumber(l.Inst, o[stuname.M_time], 0))
	if slot == 1 {
		return speed
	}
	return expr.Vec3{X: vel[0], Y: vel[1], Z: vel[2]}
}

// leapLaunch is: with a flight time above 0, velocity = (to - from) / t - 0.5 * gravity * t + extra
// (float32 lanes), and its length when its square is above 1.1754944e-36; else zero and 0.
func leapLaunch(from, to, gravity, extra [3]float64, t float64) ([3]float64, float64) {
	var vel [3]float64
	if !(t > 0) {
		return vel, 0
	}
	for i := range vel {
		d := expr.F32(expr.F32(to[i]-from[i]) / t)
		vel[i] = expr.F32(expr.F32(d-expr.F32(expr.F32(0.5*gravity[i])*t)) + extra[i])
	}
	sq := expr.F32(expr.F32(expr.F32(vel[1]*vel[1])+expr.F32(vel[0]*vel[0])) + expr.F32(vel[2]*vel[2]))
	if !(sq > 1.1754943508222875e-36) {
		return vel, 0
	}
	return vel, expr.F32(math.Sqrt(sq))
}
