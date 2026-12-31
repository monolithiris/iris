// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// GrappleQuery is what a FindGrapple state asks its world's ledge finder: the aim (From, Dir), the finder's range, cone half
// angle (radians) and vertical allowance, its constraints, and whether the way down from a ledge is checked for kill volumes and
// the map's markup spheres count.
type GrappleQuery struct {
	From, Dir           expr.Vec3
	Range, Angle, Bias  float64
	Spheres             []GrappleSphere
	Sights              []GrappleSight
	KillVolumes, Markup bool
}

// GrappleSphere is a sphere constraint (STUStatescriptFindGrappleSphereConstraint): a candidate must be inside it (Inside,
// m_acceptInsideRadius) or outside it.
type GrappleSphere struct {
	Center expr.Vec3
	Radius float64
	Inside bool
}

// GrappleSight is a line-of-sight constraint (STUStatescriptFindGrappleLOSConstraint): the line from a candidate moved by From
// to To must be clear.
type GrappleSight struct {
	From, To expr.Vec3
}

// GrappleFound is a found ledge: where the body hangs, the ledge's point and where the rope attaches (the finder's fourth,
// fifth and third outputs).
type GrappleFound struct {
	Hang, Ledge, Attach expr.Vec3
}

// GrappleFinder is a world whose map's navigation can be searched for a ledge to grapple to (driver.BodyWorld.FindGrapple).
type GrappleFinder interface {
	FindGrapple(q GrappleQuery) (GrappleFound, bool)
}

func registerFindGrapple(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &findGrapple{Base: runtime.Base{State: s}} }, "STUStatescriptStateFindGrapple")
}

// findGrapple is STUStatescriptStateFindGrapple (the Sniper's 0x142C n39: her relocation). CODE: its begin (
// slot 23) and its timer event 1 run: the search (the 's
// ) and, when it finds nothing, a timer of max(0.05, m_recheckPeriod) s, rounded to the millisecond, that runs it
// again. The search needs m_findLedgeAngleDegrees (+0x108) and m_findLedgeRange (+0x118) above 0 and the state's entity's
// character mover; it evaluates m_fromPosition (+0xF8) and m_toDirection (+0x100), fills the finder's parameters
// , m_checkKillVolumes (+0x140),
// the markup spheres when m_checkMarkupConstraints (+0x148: every entity tagged 0x0D600000000006B4, radius 3) and the
// constraints of m_constraints (+0xE8), and calls the finder; on a ledge it writes m_hangPos (+0x128),
// m_ledgePos (+0x130) and m_attachPos (+0x138) and asks the state to finish, which follows m_onFinishedPlug.
type findGrapple struct {
	runtime.Base
}

// findGrappleRetry is the timer param of the retry.
const findGrappleRetry = 1

// findGrappleLeast is the least retry period.
const findGrappleLeast = 0.05

func (s *findGrapple) OnEnter() { s.search() }

func (s *findGrapple) Timer(param int) {
	if param == findGrappleRetry {
		s.search()
	}
}

func (s *findGrapple) search() {
	if s.find() {
		return
	}
	period := max(findGrappleLeast, s.number("m_recheckPeriod", 0))
	s.TimerAt(int(math.Round(period*1000)), findGrappleRetry, false)
}

// find runs the search; true when it found a ledge (and wrote the three points and finished the state).
func (s *findGrapple) find() bool {
	angle, reach := s.number("m_findLedgeAngleDegrees", 0), s.number("m_findLedgeRange", 0)
	if !(angle > 0) || !(reach > 0) {
		return false
	}
	world, ok := s.Inst.Comp.World.(GrappleFinder)
	if !ok {
		return false
	}
	q := GrappleQuery{
		From: s.vector("m_fromPosition"), Dir: s.vector("m_toDirection"),
		Range: reach, Angle: float64(float32(angle) * 0.017453292), Bias: s.number("m_findLedgeVerticalBias", 1),
		KillVolumes: s.flag("m_checkKillVolumes"), Markup: s.flag("m_checkMarkupConstraints"),
	}
	for _, item := range data.Lst(s.Field("m_constraints")) {
		c, isObject := item.(data.Object)
		if !isObject {
			continue
		}
		switch c["$"] {
		case "STUStatescriptFindGrappleSphereConstraint":
			q.Spheres = append(q.Spheres, GrappleSphere{
				Center: s.vectorOf(c["m_center"]), Radius: s.numberOf(c["m_radius"], 0), Inside: s.flagOf(c["m_acceptInsideRadius"]),
			})
		case "STUStatescriptFindGrappleLOSConstraint":
			q.Sights = append(q.Sights, GrappleSight{From: s.vectorOf(c["m_from"]), To: s.vectorOf(c["m_to"])})
		}
	}
	found, ok := world.FindGrapple(q)
	if !ok {
		return false
	}
	for field, v := range map[string]expr.Vec3{"m_hangPos": found.Hang, "m_ledgePos": found.Ledge, "m_attachPos": found.Attach} {
		if target, has := expr.Lvalue(s.Field(field)); has {
			s.Inst.Write(target, true, v)
		}
	}
	s.RequestFinish(0)
	return true
}

func (s *findGrapple) number(field string, unset float64) float64 {
	return s.numberOf(s.Field(field), unset)
}
func (s *findGrapple) vector(field string) expr.Vec3 { return s.vectorOf(s.Field(field)) }
func (s *findGrapple) flag(field string) bool        { return s.flagOf(s.Field(field)) }

// numberOf is a config as a float, unset when absent or unanswered.
func (s *findGrapple) numberOf(cfg any, unset float64) float64 {
	if cfg == nil {
		return unset
	}
	v := s.Inst.Evaluate(cfg, nil)
	if v == nil {
		return unset
	}
	return expr.ToFloat(v, unset)
}

// vectorOf is a config as a vector, the zero vector when absent or no vector.
func (s *findGrapple) vectorOf(cfg any) expr.Vec3 {
	if cfg == nil {
		return expr.Vec3{}
	}
	v, _ := s.Inst.Evaluate(cfg, nil).(expr.Vec3)
	return v
}

func (s *findGrapple) flagOf(cfg any) bool {
	return cfg != nil && expr.Truthy(s.Inst.Evaluate(cfg, nil))
}
