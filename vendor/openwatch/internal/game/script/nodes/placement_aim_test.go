// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/placement"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The placement aim's begin binds its third output, the point's speed, to the node's field at +0x1C0, which the
// client's field registration names m_out_posChangeSpeed, as it binds the
// point and the valid byte to +0x198 and +0x1A0. m_out_surfaceEntity (the server's carrier, HYPOTHESIS) keeps its own value until a
// point is found.
func TestThePlacementAimBindsItsSpeedToTheFieldAt0x1C0(t *testing.T) {
	t.Parallel()
	const point, valid, speedField, carrierField = 432, 983, 1002, 1883
	_, inst := graphOf(t, 1, stateNode(0, stuname.STUStatescriptStateFindGround, `, "m_out_validatedPos": `+dynamicVar(point)+`, "m_out_foundValidPos": `+
		dynamicVar(valid)+`, "m_out_posChangeSpeed": `+dynamicVar(speedField)+`, "m_out_surfaceEntity": `+dynamicVar(carrierField)))
	writeVar(inst, speedField, 5)
	writeVar(inst, carrierField, 7)
	inst.State(0).Begin(0)
	if !inst.State(0).Active {
		t.Fatal("the aim did not begin")
	}
	if got, ok := varOf(inst, speedField).(float64); !ok || got != 0 {
		t.Errorf(stuname.M_out_posChangeSpeed+"'s variable reads %#v while the aim runs, want the speed output 0.0", varOf(inst, speedField))
	}
	if !varIs(inst, carrierField, 7) {
		t.Errorf(stuname.M_out_surfaceEntity+"'s variable reads %#v, want its own 7 (no point found, not bound by the client)", varOf(inst, carrierField))
	}
	if got, ok := varOf(inst, point).(expr.Vec3); !ok || got != (expr.Vec3{}) {
		t.Errorf("the point's variable reads %#v, want the empty point", varOf(inst, point))
	}
}

type switchedAimSurface struct {
	runtime.BaseWorld
	answer placement.AimAnswer
}

func (w *switchedAimSurface) FindAim(uint32, placement.AimQuery) (placement.AimAnswer, bool) {
	return w.answer, true
}

func (w *switchedAimSurface) EntityFrame(uint32) (expr.Frame, bool) {
	return expr.YawFrame(expr.Vec3{X: 270, Y: 273, Z: 240}, 0), true
}

func TestPlacementAimClearsThePreviousCarrierOnWorldGround(t *testing.T) {
	t.Parallel()
	const position, carrier = 985, 1883
	w := &switchedAimSurface{answer: placement.AimAnswer{
		Found: true, Point: placement.Vec{273, 274, 242}, Carrier: 0x80000081,
	}}
	c, inst := castRig(t, w, node(0, 0, stuname.STUStatescriptStateFindGround,
		`, "m_out_serverValidatedPos": `+dynamicVar(position)+`, "m_out_surfaceEntity": `+dynamicVar(carrier)))
	writeVar(inst, carrier, 0)
	c.RunFrame(0, nil)
	s := inst.State(0)
	s.Begin(0)
	s.H.PlugEnter("m_serverCheckPosition")
	s.End(true)
	if got := expr.ToEntity(varOf(inst, carrier)); got != w.answer.Carrier {
		t.Fatalf("the first cast did not keep its carrier: %#x", got)
	}
	if got := varOf(inst, position); got != (expr.Vec3{X: 3, Y: 1, Z: 2}) {
		t.Fatalf("the first destination is %v, want the carrier-local point", got)
	}

	w.answer = placement.AimAnswer{Found: true, Point: placement.Vec{21, 267, 305}}
	s.Begin(0)
	s.H.PlugEnter("m_serverCheckPosition")
	s.End(true)
	if got := varOf(inst, position); got != (expr.Vec3{X: 21, Y: 267, Z: 305}) {
		t.Fatalf("the second destination is %v, want the world point", got)
	}
	if got := varOf(inst, carrier); got != 0 {
		t.Errorf("the world point still uses carrier %v, which would transform it twice", got)
	}
}

// 0x622, 0x156B and 0x1902 name one variable for both points and turn it by the carrier behind the found plug: from the confirm on
// it holds the point in the carrier's space, also after the end. On a payload the drawn world point was turned again (issue #436).
func TestAPlacementAimWithOneVariableForBothPointsGivesTheCarriersPoint(t *testing.T) {
	t.Parallel()
	const position, carrier = 2478, 1883
	w := &switchedAimSurface{answer: placement.AimAnswer{
		Found: true, Point: placement.Vec{273, 274, 242}, Carrier: 0x80000081,
	}}
	c, inst := castRig(t, w, node(0, 0, stuname.STUStatescriptStateFindGround,
		`, "m_out_validatedPos": `+dynamicVar(position)+`, "m_out_serverValidatedPos": `+dynamicVar(position)+
			`, "m_out_surfaceEntity": `+dynamicVar(carrier)))
	writeVar(inst, carrier, 0)
	c.RunFrame(0, nil)
	s := inst.State(0)
	s.Begin(0)
	world, local := expr.Vec3{X: 273, Y: 274, Z: 242}, expr.Vec3{X: 3, Y: 1, Z: 2}
	if got := varOf(inst, position); got != world {
		t.Fatalf("before the confirm the point is %v, want the drawn world point %v", got, world)
	}
	s.H.PlugEnter("m_serverCheckPosition")
	if got := varOf(inst, position); got != local {
		t.Errorf("behind the found plug the point is %v, want the carrier's %v", got, local)
	}
	s.End(true)
	if got := varOf(inst, position); got != local {
		t.Errorf("after the end the point is %v, want the carrier's %v", got, local)
	}
	if got := expr.ToEntity(varOf(inst, carrier)); got != w.answer.Carrier {
		t.Errorf("the carrier is %#x, want %#x", got, w.answer.Carrier)
	}
}
