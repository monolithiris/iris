// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// InstanceAsker is a statescript instance as the asker of a search: its config vars evaluate in its own context, with
// the query config vars (Native) answered from the world's facts and the others as its own world answers them.
func InstanceAsker(w World, inst *runtime.Instance) Asker { return &instanceAsker{w: w, inst: inst} }

type instanceAsker struct {
	w     World
	inst  *runtime.Instance
	state *runtime.State // the state that asks, for the searches that grow with its time (growthOf); nil: none
}

// stateClock is an asker that is a running state: the ms since it began.
type stateClock interface{ stateMS() int }

func (a *instanceAsker) stateMS() int {
	if a.state == nil {
		return 0
	}
	return a.state.Now() - a.state.Start
}

func (a *instanceAsker) Entity() uint32 { return a.inst.Comp.Entity }

// Names are the instance's version tables' names (the sight test's points, seesPoints).
func (a *instanceAsker) Names() *expr.Names { return a.inst.Comp.Names() }

func (a *instanceAsker) Evaluate(cfg any) expr.Value {
	return expr.Evaluate(cfg, &searchContext{InstanceContext: a.inst.Context(nil), a: a})
}

func (a *instanceAsker) EvaluateRef(cfg any) expr.Value {
	return expr.EvaluateRef(cfg, &searchContext{InstanceContext: a.inst.Context(nil), a: a})
}

func (a *instanceAsker) EvaluateFor(cfg any, candidate uint32) expr.Value {
	defer a.inst.WithParam(Candidate, expr.Entity{ID: candidate})()
	return a.Evaluate(cfg)
}

func (a *instanceAsker) EvaluateForTarget(cfg any, candidate uint32) expr.Value {
	defer a.inst.WithParam(runtime.EntityParam, expr.Entity{ID: candidate})()
	return a.Evaluate(cfg)
}

// searchContext is an instance's context whose query config vars the world's facts answer.
type searchContext struct {
	*runtime.InstanceContext
	a *instanceAsker
}

// EntityValid: a search holds the entities its world has facts of, besides those its instance's world holds. The stock
// evaluators that need a held entity then answer for a search's own candidates.
func (c *searchContext) EntityValid(entity uint32) bool {
	if _, known := c.a.w.Facts(entity); known {
		return true
	}
	return c.InstanceContext.EntityValid(entity)
}

func (c *searchContext) Native(cfg expr.Config) expr.Value {
	if v, ok := Native(c.a.w, cfg, c.a); ok {
		return v
	}
	return c.InstanceContext.Native(cfg)
}

// DistancesOf is Distances for a running TrackTargets state.
func DistancesOf(w World, s *runtime.State, entities []uint32) []float64 {
	return Distances(w, s.Node.Fields, InstanceAsker(w, s.Inst), entities)
}

// SearchOf is the search of a TrackTargets state in a world.
func SearchOf(w World, s *runtime.State) []uint32 {
	return Search(w, s.Node.Fields, &instanceAsker{w: w, inst: s.Inst, state: s})
}

// WaveFrameOf is the origin, level axis and spread in degrees of a ticked Shockwave, read as its search reads them.
func WaveFrameOf(w World, s *runtime.State) (origin, axis [3]float64, cone float64, ok bool) {
	shape, ok := shapeOf(w, s.Node.Fields, InstanceAsker(w, s.Inst))
	if !ok || !shape.hasAxis {
		return origin, axis, 0, false
	}
	return shape.centre, normal([3]float64{shape.axis[0], 0, shape.axis[2]}), shape.cone, true
}
