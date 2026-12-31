// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// wallTest is STUStatescriptStateTrackSlamming, the wall test of a charge or a slam (after commit c6a7e5c6,
// nodes/wallprobe.go, read again in the 1.74 client and in the beta's older version of the class, beta and its
// ): it writes into m_out_Slammed whether the body's way ahead is blocked, by a trial move of the body's mover.
//
// CODE:
// - the enter: unless the component's slot +0x148 says so, it writes false and has the state
// ticked; HYPOTHESIS (gap-wall-test): the server's component is not that case;
// - the tick (junk code up to the mover's lookup): with the body's mover found, unless the mover moves without its
// collision (: its +0x14D8 and +0x4D0 and every hung modifier's slot +0x78; then only a node that sets m_enableCharacterCollision
// tests, and none of the install's 5 does) it runs the trial with the reach m_traceDist (+0xF0, default 0,
// ) and writes asin(answer) < m_angleToleranceInDegrees x nodes.walltest.degree (+0xE8, default nodes.walltest.angle_default;
// asin, the compare) into m_out_Slammed, every tick;
// - the trial (mover.WallProgress) reads m_traceDir (+0xF8) as the way, a vector (not an entity: the data gives an
// entity variable 2083 and an expression of two vector variables), m_velocityBased (+0x100) the slide, m_iterations (+0x128) the
// steps (default nodes.walltest.steps_default), m_gravityScale (+0x120) the gravity scale, m_disableAirDecel (+0x110), m_disableGroundDecel
// (+0x108) and m_enableCharacterCollision (+0x118) the trial's flags; the mover takes the way, the reach, the steps and the slide.
//
// DATA (graph cache d29): 5 nodes in 5 graphs (0x7D pos 9, 0x1408 pos 9, 0x1537 pos 37 at 45, 45 and 60 degrees with the reach
// twice an entity variable 536 plus the entity's own size, and the defaults; 0xD06 pos 17 at 37.5 degrees and 0xD07 pos 43 at
// 44, which set the slide, one step, gravity 0.001 and 0, and both m_disableAirDecel and m_disableGroundDecel, with a way of their own). A true
// answer ends the charge (the graphs' use).
const wallTestClass = stuname.STUStatescriptStateTrackSlamming

// WallQuery is a wall test as the state asks its world.
type WallQuery struct {
	Entity uint32
	// Direction is m_traceDir evaluated (HasDirection false: the node gives none, the body's facing is the way).
	Direction    expr.Vec3
	HasDirection bool
	// Reach is m_traceDist in metres, Steps m_iterations (or its default), Slide m_velocityBased.
	Reach float64
	Steps int
	Slide bool
}

// WallTester is a world whose mover runs a wall test's trial: the dot of what the trial found with the way, in [-1, 1] (1: the
// way is clear). Known false when it has no mover for the entity or no map to move in.
type WallTester interface {
	WallProgress(q WallQuery) (progress float64, known bool)
}

type wallTest struct {
	runtime.Base
}

func (w *wallTest) OnEnter() {
	store(w.Inst, w.Field(stuname.M_out_Slammed), false, nil, nil)
	w.Ticks()
}

func (w *wallTest) Tick() {
	w.test()
	w.Base.Tick()
}

func (w *wallTest) test() {
	tester, ok := w.Inst.Comp.World.(WallTester)
	if !ok {
		return
	}
	numbers := w.Inst.Comp.Names().WallTest()
	q := WallQuery{Entity: w.Inst.Comp.Entity, Steps: numbers.StepsDefault}
	if cfg := w.Field(stuname.M_traceDist); cfg != nil {
		q.Reach = expr.F32(expr.Float(w.Evaluate(cfg, false)))
	}
	if cfg := w.Field(stuname.M_traceDir); cfg != nil {
		q.Direction, q.HasDirection = w.Evaluate(cfg, false).(expr.Vec3)
	}
	if cfg := w.Field(stuname.M_iterations); cfg != nil {
		q.Steps = expr.Int(w.Evaluate(cfg, false))
	}
	if cfg := w.Field(stuname.M_velocityBased); cfg != nil {
		q.Slide = expr.Truthy(w.Evaluate(cfg, false))
	}
	progress, known := tester.WallProgress(q)
	if !known {
		return
	}
	angle := numbers.AngleDefault
	if cfg := w.Field(stuname.M_angleToleranceInDegrees); cfg != nil {
		angle = expr.Float(w.Evaluate(cfg, false))
	}
	limit := expr.F32(expr.F32(angle) * numbers.Degree)
	blocked := limit > float64(clientmath.AsinPoly(float32(progress)))
	store(w.Inst, w.Field(stuname.M_out_Slammed), blocked, nil, nil)
}

func registerWallTest(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &wallTest{Base: runtime.Base{State: s}} }, wallTestClass)
}
